package daemon

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"hello/internal/runloop"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var errDeliveryLease = errors.New("delivery runtime lease unavailable")
var errDeliveryLeaseRetry = errors.New("delivery runtime lease temporarily unavailable")

const deliveryLeaseRefresh = 3 * time.Second
const deliveryLeaseRetryLimit = 3

type deliveryLease struct {
	active      bool
	application pgtype.UUID
	generation  int64
	instance    pgtype.UUID
	refresh     func(context.Context) (bool, error)
	replaced    func(context.Context) bool
	settlement  time.Duration
}

func (c *Configuration) prepareDeliveryLease(ctx context.Context, pool *pgxpool.Pool) (*deliveryLease, error) {
	app := c.delivery.application
	scope := func(ctx context.Context) (generation int64, active bool, err error) {
		err = pool.QueryRow(ctx, `SELECT generation,active FROM public.delivery_worker_scope($1)`, app).Scan(&generation, &active)
		return generation, active, err
	}
	generation, _, err := scope(ctx)
	if err != nil || generation < 0 {
		return nil, errDeliveryLease
	}
	if generation == 0 {
		if c.requireDeliveryLease {
			return nil, errDeliveryLease
		}
		return nil, nil
	}
	var authorized bool
	err = pool.QueryRow(ctx, `SELECT coalesce(has_function_privilege(
		to_regprocedure('public.lock_delivery_generation(bigint,bigint,uuid)'), 'EXECUTE'), false)`).Scan(&authorized)
	if err != nil || !authorized {
		return nil, errDeliveryLease
	}
	instance := pgtype.UUID{Valid: true}
	if _, err := rand.Read(instance.Bytes[:]); err != nil {
		return nil, errDeliveryLease
	}
	instance.Bytes[6] = instance.Bytes[6]&0x0f | 0x40
	instance.Bytes[8] = instance.Bytes[8]&0x3f | 0x80
	refresh := func(ctx context.Context) (bool, error) {
		query, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		var acknowledged bool
		err := pool.QueryRow(query, `SELECT public.acknowledge_application_runtime($1,$2,'DELIVERY',$3,$4)`,
			app, generation, c.policyHash[:], instance).Scan(&acknowledged)
		if retryDeliveryLease(err) {
			return false, errDeliveryLeaseRetry
		}
		if err != nil || !acknowledged {
			return false, errDeliveryLease
		}
		current, active, err := scope(query)
		if retryDeliveryLease(err) {
			return false, errDeliveryLeaseRetry
		}
		if err != nil || current != generation {
			return false, errDeliveryLease
		}
		return active, nil
	}
	replaced := func(ctx context.Context) bool {
		query, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		var approved bool
		err := pool.QueryRow(query, `SELECT public.delivery_generation_replaced($1,$2,$3)`,
			app, generation, instance).Scan(&approved)
		return err == nil && approved
	}
	return &deliveryLease{
		application: app, generation: generation, instance: instance, refresh: refresh, replaced: replaced,
		settlement: c.delivery.transport.RequestTimeout + 10*time.Second,
	}, nil
}

func retryDeliveryLease(err error) bool {
	var pgErr *pgconn.PgError
	return errors.Is(err, context.DeadlineExceeded) || pgconn.SafeToRetry(err) ||
		(errors.As(err, &pgErr) && (pgErr.Code == "55P03" || pgErr.Code == "57014"))
}

func (l *deliveryLease) start(ctx context.Context, pool *pgxpool.Pool) error {
	active, err := l.refresh(ctx)
	if err != nil {
		return err
	}
	var registered bool
	err = pool.QueryRow(ctx, `SELECT public.register_delivery_generation_fence($1,$2,$3)`,
		l.application, l.generation, l.instance).Scan(&registered)
	if err != nil || !registered {
		return errDeliveryLease
	}
	l.active = active
	return nil
}

func (l *deliveryLease) run(ctx context.Context, work func(context.Context) error) error {
	ready := make(chan struct{})
	if l.active {
		close(ready)
	}
	return runloop.RunGroup(ctx, func(ctx context.Context) error {
		active := l.active
		retries := 0
		ticker := time.NewTicker(deliveryLeaseRefresh)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return context.Cause(ctx)
			case <-ticker.C:
				current, err := l.refresh(ctx)
				if err != nil || (active && !current) {
					if active && l.replaced != nil && l.replaced(ctx) {
						return l.waitForSettlement(ctx, ticker.C)
					}
					if retries < deliveryLeaseRetryLimit && errors.Is(err, errDeliveryLeaseRetry) {
						// The ledger still checks lease expiry before authorizing
						// new work during transient database contention.
						retries++
						continue
					}
					return errDeliveryLease
				}
				retries = 0
				if current && !active {
					active = true
					close(ready)
				}
			}
		}
	}, func(ctx context.Context) error {
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-ready:
			if ctx.Err() != nil {
				return context.Cause(ctx)
			}
			return work(ctx)
		}
	})
}

// waitForSettlement leaves already-authorized provider I/O and ledger result
// writes alive during a planned replacement. The database fences new sends.
func (l *deliveryLease) waitForSettlement(ctx context.Context, ticks <-chan time.Time) error {
	deadline := time.NewTimer(l.settlement)
	defer deadline.Stop()
	for {
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-deadline.C:
			return errDeliveryLease
		case <-ticks:
			if !l.replaced(ctx) {
				return errDeliveryLease
			}
		}
	}
}
