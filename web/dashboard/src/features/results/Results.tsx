import { useState } from 'react';
import { useParams, useSearchParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { ArrowRightIcon, ArrowPathIcon, QueueListIcon } from '@heroicons/react/24/outline';
import { Button } from '@astryxdesign/core/Button';
import { Banner } from '@astryxdesign/core/Banner';
import { Card } from '@astryxdesign/core/Card';
import { Collapsible } from '@astryxdesign/core/Collapsible';
import { EmptyState } from '@astryxdesign/core/EmptyState';
import { Icon } from '@astryxdesign/core/Icon';
import { Link } from '@astryxdesign/core/Link';
import { Grid } from '@astryxdesign/core/Grid';
import { SegmentedControl, SegmentedControlItem } from '@astryxdesign/core/SegmentedControl';
import { HStack, VStack } from '@astryxdesign/core/Stack';
import { Table, proportional } from '@astryxdesign/core/Table';
import { Text } from '@astryxdesign/core/Text';
import { data } from '../../lib/api/client';
import type { Campaign, Page } from '../../lib/api/types';
import { Failure, Loading, Status } from '../../components/ui/Feedback';
import { PageFrame } from '../../components/ui/PageFrame';
import { ListEmptyState } from '../../components/ui/ListEmptyState';

import { campaignNavigation } from '../campaigns/navigation';

type Statistics = {
  schema_version: number;
  snapshot_complete: boolean;
  observation_coverage: string;
  counts: null | Record<string, number>;
};
type Delivery = {
  id: string;
  user_id: string;
  installation_id: string | null;
  status: string;
  sent_at: string | null;
  delivered_at: string | null;
  opened_at: string | null;
};
type Read = { id: string; user_id: string; read_at: string };
type HistoryRow = Record<string, unknown> & { id: string; user_id: string };

const activePhases: Record<string, { title: string; description: string } | undefined> = {
  SCHEDULED: {
    title: 'Waiting for scheduled delivery',
    description: 'Delivery results will become available after processing starts.',
  },
  QUEUED: {
    title: 'Queued for delivery',
    description: 'The campaign is waiting to be processed. Refresh to check its progress.',
  },
  PROCESSING: {
    title: 'Delivery is in progress',
    description: 'Provider acknowledgements and device reports can arrive at different times.',
  },
};

const timestampFormatter = new Intl.DateTimeFormat('en-GB', {
  dateStyle: 'medium',
  timeStyle: 'short',
});

function timestamp(value: string | null | undefined) {
  if (!value) return '—';
  const date = new Date(value);
  return Number.isFinite(date.getTime()) ? timestampFormatter.format(date) : '—';
}
function count(value: number | undefined) {
  return value !== undefined && Number.isSafeInteger(value) && value >= 0
    ? value.toLocaleString('en-GB')
    : '—';
}

export default function Results() {
  const { appId = '', campaignId = '' } = useParams();
  const path = `/apps/${appId}/campaigns/${campaignId}`;
  const [search] = useSearchParams();
  const navigation = campaignNavigation(appId, search);
  const detailHref = navigation.withContext(path);
  const [tab, setTab] = useState<'deliveries' | 'reads'>('deliveries');
  const [cursors, setCursors] = useState<string[]>([]);
  const campaign = useQuery({
    queryKey: ['campaign', appId, campaignId],
    queryFn: ({ signal }) => data<Campaign>(path, signal),
  });
  const resultsEnabled = campaign.isSuccess && !!campaign.data && campaign.data.status !== 'DRAFT';
  const statistics = useQuery({
    queryKey: ['statistics', appId, campaignId],
    queryFn: ({ signal }) => data<Statistics>(`${path}/statistics`, signal),
    enabled: resultsEnabled,
  });
  const history = useQuery({
    queryKey: ['history', appId, campaignId, tab, cursors.at(-1) ?? ''],
    enabled: resultsEnabled,
    queryFn: ({ signal }) =>
      data<Page<Delivery | Read>>(
        `${path}/${tab}?limit=20${cursors.length ? `&after_id=${encodeURIComponent(cursors.at(-1)!)}` : ''}`,
        signal,
      ),
  });
  const phase = activePhases[campaign.data?.status ?? ''];
  const metrics = [
    { key: 'targeted_users', label: 'Targeted users', note: 'Snapshot at preparation' },
    {
      key: 'provider_accepted_devices',
      label: 'Devices accepted by provider',
      note: 'Provider acknowledgement only',
    },
    {
      key: 'observed_devices',
      label: 'Devices reporting receipt',
      note: 'Based on reports from the recipient app',
    },
    { key: 'opened_users', label: 'Users who opened', note: 'Unique users observed' },
  ];
  const items = (history.data?.items ?? []) as HistoryRow[];

  const historyFooter =
    !history.isPending &&
    !history.isError &&
    (!!history.data?.items.length || cursors.length > 0) ? (
      <HStack gap={3} wrap="wrap" hAlign="between" vAlign="center">
        <Text>Page {cursors.length + 1}</Text>
        <HStack gap={2}>
          <Button
            label="Previous"
            variant="secondary"
            size="sm"
            isDisabled={!cursors.length || history.isFetching}
            onClick={() => setCursors((current) => current.slice(0, -1))}
          />
          <Button
            label="Next"
            variant="secondary"
            size="sm"
            isDisabled={!history.data?.next_after_id || history.isFetching}
            onClick={() => {
              const next = history.data?.next_after_id;
              if (next) setCursors((current) => [...current, next]);
            }}
          />
        </HStack>
      </HStack>
    ) : undefined;
  return (
    <PageFrame
      title="Delivery results"
      description={campaign.data?.title}
      back={
        navigation.fromLogs
          ? navigation.back
          : { label: 'Back to campaign details', href: detailHref }
      }
      footer={historyFooter}
      actions={
        <Button
          label="Refresh"
          variant="secondary"
          icon={<Icon icon={ArrowPathIcon} size="sm" />}
          isDisabled={campaign.isFetching || statistics.isFetching || history.isFetching}
          onClick={async () => {
            const refreshed = await campaign.refetch();
            if (refreshed.isSuccess && refreshed.data.status !== 'DRAFT') {
              void statistics.refetch({ cancelRefetch: false });
              void history.refetch({ cancelRefetch: false });
            }
          }}
        />
      }
    >
      <HStack gap={2} wrap="wrap" vAlign="center">
        {navigation.fromLogs && <Link href={detailHref}>Campaign details</Link>}
        <Text type="supporting" color="secondary">
          Campaign #{campaignId}
        </Text>
        {campaign.data && <Status value={campaign.data.status} />}
      </HStack>
      {campaign.isPending ? (
        <Loading />
      ) : campaign.isError ? (
        <Failure error={campaign.error} retry={() => void campaign.refetch()} />
      ) : campaign.data?.status === 'DRAFT' ? (
        <ListEmptyState
          icon={QueueListIcon}
          title="Campaign has not been sent"
          description="Send or schedule this campaign from its detail page."
          action={
            <Link href={detailHref}>
              Review campaign <Icon icon={ArrowRightIcon} size="sm" />
            </Link>
          }
        />
      ) : (
        <VStack gap={6}>
          {phase && (
            <Banner
              status="info"
              role="status"
              title={phase.title}
              description={phase.description}
            />
          )}
          {statistics.dataUpdatedAt > 0 && (
            <Text aria-live="polite" type="supporting" color="secondary">
              Statistics last checked {timestampFormatter.format(statistics.dataUpdatedAt)}
            </Text>
          )}
          <Collapsible trigger="A message arrived, but no receipt is shown?" defaultIsOpen={false}>
            <Text>
              Device reports depend on the recipient app. Check its session, API connection, and
              reporting of DELIVERED and OPENED events. A zero means the backend has not observed a
              receipt; it does not prove the message was not received. Do not resend only to refresh
              these counts.
            </Text>
          </Collapsible>
          {statistics.isPending ? (
            <Loading />
          ) : statistics.isError ? (
            <Failure error={statistics.error} retry={() => void statistics.refetch()} />
          ) : statistics.data?.schema_version !== 1 ||
            !statistics.data.snapshot_complete ||
            statistics.data.counts === null ? (
            phase &&
            statistics.data?.schema_version === 1 &&
            !statistics.data.snapshot_complete ? null : (
              <Banner
                status="warning"
                role="status"
                title="Statistics are incomplete"
                description="The audience snapshot is unavailable or this campaign uses an earlier format. This does not mean the result is zero."
              />
            )
          ) : (
            <VStack gap={3}>
              <Grid columns={{ minWidth: 220, max: 4 }} gap={3}>
                {metrics.map((metric) => (
                  <Card key={metric.key}>
                    <VStack gap={1}>
                      <Text>{metric.label}</Text>
                      <Text size="2xl" weight="bold">
                        {count(statistics.data.counts?.[metric.key])}
                      </Text>
                      <Text color="secondary">{metric.note}</Text>
                    </VStack>
                  </Card>
                ))}
              </Grid>
              <Text color="secondary">
                These counts use different units and coverage, so they cannot be added into one
                delivery total.
              </Text>
            </VStack>
          )}
          <HStack gap={3} wrap="wrap" hAlign="between" vAlign="center">
            <SegmentedControl
              value={tab}
              label="Results view"
              onChange={(value) => {
                if (value === 'deliveries' || value === 'reads') {
                  setTab(value);
                  setCursors([]);
                }
              }}
            >
              <SegmentedControlItem value="deliveries" label="Deliveries" />
              <SegmentedControlItem value="reads" label="Opens" />
            </SegmentedControl>
            <Text color="secondary">
              Time zone: {Intl.DateTimeFormat().resolvedOptions().timeZone}
            </Text>
          </HStack>
          {history.isPending ? (
            <Loading />
          ) : history.isError ? (
            <Failure error={history.error} retry={() => void history.refetch()} />
          ) : items.length === 0 ? (
            <EmptyState
              title={
                cursors.length
                  ? 'No records on this page'
                  : `No ${tab === 'reads' ? 'open' : 'delivery'} records yet`
              }
              description={
                cursors.length
                  ? 'Use Previous to see earlier records.'
                  : tab === 'reads'
                    ? 'Open records appear when the recipient app reports that someone opened the notification.'
                    : 'Delivery records appear when the campaign is processed for its target devices.'
              }
              isCompact
            />
          ) : (
            <Table
              density="balanced"
              hasHover
              data={items}
              idKey="id"
              columns={
                tab === 'deliveries'
                  ? [
                      {
                        key: 'user_id',
                        header: 'User',
                        width: proportional(1, { minWidth: 140 }),
                        renderCell: (item) => (
                          <VStack gap={1}>
                            <Text>#{item.user_id}</Text>
                            <Text type="supporting" color="secondary">
                              Record #{item.id}
                            </Text>
                            {(item as Delivery).installation_id && (
                              <Text type="supporting" color="secondary">
                                Installation {(item as Delivery).installation_id}
                              </Text>
                            )}
                          </VStack>
                        ),
                      },
                      {
                        key: 'status',
                        header: 'Device status',
                        width: proportional(1, { minWidth: 160 }),
                        renderCell: (item) => <Status value={(item as Delivery).status} />,
                      },
                      {
                        key: 'sent_at',
                        header: 'Delivery timeline',
                        width: proportional(2, { minWidth: 220 }),
                        renderCell: (item) => {
                          const delivery = item as Delivery;
                          return (
                            <VStack gap={1}>
                              <Text type="supporting">
                                Provider accepted: {timestamp(delivery.sent_at)}
                              </Text>
                              <Text type="supporting">
                                Device receipt: {timestamp(delivery.delivered_at)}
                              </Text>
                              <Text type="supporting">Opened: {timestamp(delivery.opened_at)}</Text>
                            </VStack>
                          );
                        },
                      },
                    ]
                  : [
                      {
                        key: 'user_id',
                        header: 'User',
                        width: proportional(1, { minWidth: 140 }),
                        renderCell: (item) => (
                          <VStack gap={0}>
                            <Text>#{item.user_id}</Text>
                            <Text color="secondary">Record #{item.id}</Text>
                          </VStack>
                        ),
                      },
                      {
                        key: 'read_at',
                        header: 'Open time',
                        width: proportional(1, { minWidth: 160 }),
                        renderCell: (item) => timestamp((item as Read).read_at),
                      },
                    ]
              }
            />
          )}
        </VStack>
      )}
    </PageFrame>
  );
}
