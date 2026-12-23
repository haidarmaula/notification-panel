import { Fragment, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Button } from '@astryxdesign/core/Button';
import { Divider } from '@astryxdesign/core/Divider';
import { EmptyState } from '@astryxdesign/core/EmptyState';
import { HStack, VStack } from '@astryxdesign/core/Stack';
import { Text } from '@astryxdesign/core/Text';
import { Failure, Loading, Status } from '../../components/ui/Feedback';
import { data } from '../../lib/api/client';
import type { components } from '../../lib/api/generated/staff';
import type { Page } from '../../lib/api/types';
import { failureReasonLabel } from './failure-reason';

type Delivery = components['schemas']['Delivery'];

export function FailedDevices({ path, userId }: { path: string; userId: string }) {
  const [cursors, setCursors] = useState<string[]>([]);
  const cursor = cursors.at(-1);
  const deliveries = useQuery({
    queryKey: ['campaign-failed-devices', path, userId, cursor ?? ''],
    staleTime: 0,
    queryFn: ({ signal }) => {
      const params = new URLSearchParams({ user_id: userId, status: 'FAILED', limit: '20' });
      if (cursor) params.set('after_id', cursor);
      return data<Page<Delivery>>(`${path}/deliveries?${params}`, signal);
    },
  });

  if (deliveries.isPending) return <Loading />;
  if (deliveries.isError)
    return <Failure error={deliveries.error} retry={() => void deliveries.refetch()} />;
  const { items, next_after_id: next } = deliveries.data;

  return (
    <VStack gap={4}>
      {items.length ? (
        <VStack gap={3} role="list" aria-label="Failed installations">
          {items.map((item, index) => (
            <Fragment key={item.id}>
              {index > 0 && <Divider aria-hidden="true" />}
              <VStack gap={2} role="listitem">
                <HStack gap={2} hAlign="between" vAlign="center" wrap="wrap">
                  <Text weight="semibold" wordBreak="break-word">
                    {item.failure_reason
                      ? failureReasonLabel(item.failure_reason)
                      : 'Reason unavailable'}
                  </Text>
                  <Status value={item.status} />
                </HStack>
                <VStack gap={1}>
                  <Text type="supporting" color="secondary">
                    Installation ID
                  </Text>
                  <Text wordBreak="break-word">{item.installation_id}</Text>
                </VStack>
              </VStack>
            </Fragment>
          ))}
        </VStack>
      ) : (
        <EmptyState
          title={cursor ? 'No devices on this page' : 'No failed devices found'}
          description={
            cursor
              ? 'Go back to see the previous page.'
              : 'Refresh Delivery results to check for changes.'
          }
          isCompact
        />
      )}
      {(cursor || next) && (
        <HStack gap={2} hAlign="between" vAlign="center" wrap="wrap">
          <Text>Page {cursors.length + 1}</Text>
          <HStack gap={2}>
            <Button
              label="Previous"
              size="sm"
              variant="secondary"
              isDisabled={!cursor || deliveries.isFetching}
              onClick={() => setCursors((current) => current.slice(0, -1))}
            />
            <Button
              label="Next"
              size="sm"
              variant="secondary"
              isDisabled={!next || deliveries.isFetching}
              onClick={() => {
                if (next) setCursors((current) => [...current, next]);
              }}
            />
          </HStack>
        </HStack>
      )}
    </VStack>
  );
}
