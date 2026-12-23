import { useState } from 'react';
import { useParams, useSearchParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowRightIcon, ArrowPathIcon, QueueListIcon } from '@heroicons/react/24/outline';
import { Button } from '@astryxdesign/core/Button';
import { Banner } from '@astryxdesign/core/Banner';
import { Collapsible } from '@astryxdesign/core/Collapsible';
import { EmptyState } from '@astryxdesign/core/EmptyState';
import { Icon } from '@astryxdesign/core/Icon';
import { Link } from '@astryxdesign/core/Link';
import { Grid } from '@astryxdesign/core/Grid';
import { SegmentedControl, SegmentedControlItem } from '@astryxdesign/core/SegmentedControl';
import { HStack, VStack } from '@astryxdesign/core/Stack';
import { Table, proportional, type TableColumn } from '@astryxdesign/core/Table';
import { Text } from '@astryxdesign/core/Text';
import { data } from '../../lib/api/client';
import type { Campaign, Page } from '../../lib/api/types';
import type { components } from '../../lib/api/generated/staff';
import { Failure, Loading, Status } from '../../components/ui/Feedback';
import { PageFrame } from '../../components/ui/PageFrame';
import { ListEmptyState } from '../../components/ui/ListEmptyState';

import { campaignNavigation } from '../campaigns/navigation';
import { Recipients } from './Recipients';
import { RetryFailedDevices } from './RetryFailedDevices';

type Statistics = {
  schema_version: number;
  snapshot_complete: boolean;
  observation_coverage: string;
  counts: null | Record<string, number>;
};
type Delivery = components['schemas']['Delivery'];
type Read = components['schemas']['CampaignRead'];
type HistoryRow = Record<string, unknown> & {
  id: string;
  user_id: string;
  external_id?: string;
  installation_id?: string | null;
};

const externalIDColumn: TableColumn<HistoryRow> = {
  key: 'external_id',
  header: 'External ID',
  width: proportional(1, { minWidth: 136 }),
  renderCell: (item) => (
    <Text weight="semibold" display="block">
      {item.external_id || '—'}
    </Text>
  ),
};

const userIDColumn: TableColumn<HistoryRow> = {
  key: 'user_id',
  header: 'User ID',
  width: proportional(1, { minWidth: 144 }),
  renderCell: (item) => <Text color="secondary">{item.user_id}</Text>,
};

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

function deliveryColumnWidth(minWidth: number) {
  // Grow in proportion to each column's readable width when space is available.
  return proportional(minWidth, { minWidth });
}

const deliveryColumns: TableColumn<HistoryRow>[] = [
  { ...externalIDColumn, width: deliveryColumnWidth(148) },
  {
    key: 'status',
    header: 'Device status',
    width: deliveryColumnWidth(184),
    renderCell: (item) => <Status value={(item as Delivery).status} />,
  },
  {
    key: 'sent_at',
    header: 'Provider accepted',
    width: deliveryColumnWidth(200),
    renderCell: (item) => timestamp((item as Delivery).sent_at),
  },
  {
    key: 'delivered_at',
    header: 'Device receipt',
    width: deliveryColumnWidth(156),
    renderCell: (item) => timestamp((item as Delivery).delivered_at),
  },
  {
    key: 'opened_at',
    header: 'Opened at',
    width: deliveryColumnWidth(156),
    renderCell: (item) => timestamp((item as Delivery).opened_at),
  },
  { ...userIDColumn, width: deliveryColumnWidth(172) },
  {
    key: 'id',
    header: 'Record ID',
    width: deliveryColumnWidth(184),
    renderCell: (item) => <Text color="secondary">{item.id}</Text>,
  },
  {
    key: 'installation_id',
    header: 'Installation ID',
    width: deliveryColumnWidth(192),
    renderCell: (item) => <Text color="secondary">{item.installation_id || '—'}</Text>,
  },
];

const openColumns: TableColumn<HistoryRow>[] = [
  externalIDColumn,
  {
    key: 'read_at',
    header: 'Opened at',
    width: proportional(1, { minWidth: 156 }),
    renderCell: (item) => timestamp((item as Read).read_at),
  },
  userIDColumn,
  {
    key: 'id',
    header: 'Record ID',
    width: proportional(1, { minWidth: 144 }),
    renderCell: (item) => <Text color="secondary">{item.id}</Text>,
  },
];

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
  const [tab, setTab] = useState<'recipients' | 'deliveries' | 'reads'>('recipients');
  const [cursors, setCursors] = useState<string[]>([]);
  const queryClient = useQueryClient();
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
    enabled: resultsEnabled && tab !== 'recipients',
    queryFn: ({ signal }) =>
      data<Page<Delivery | Read>>(
        `${path}/${tab}?limit=20${cursors.length ? `&after_id=${encodeURIComponent(cursors.at(-1)!)}` : ''}`,
        signal,
      ),
  });
  const phase = activePhases[campaign.data?.status ?? ''];
  const failedDevices = statistics.data?.counts?.submission_failed_devices ?? 0;
  const canRetry =
    failedDevices > 0 &&
    (campaign.data?.status === 'COMPLETED' || campaign.data?.status === 'FAILED');
  const metrics = [
    {
      key: 'provider_accepted_devices',
      usersKey: 'provider_accepted_users',
      label: 'Sent',
      note: 'Accepted by FCM',
    },
    {
      key: 'observed_devices',
      usersKey: 'observed_users',
      label: 'Received',
      note: 'Confirmed by the recipient app',
    },
    {
      key: 'submission_failed_devices',
      usersKey: 'submission_failed_users',
      label: 'Failed',
      note: 'Recorded delivery failures',
    },
  ];
  const items = (history.data?.items ?? []) as HistoryRow[];

  const historyFooter =
    tab !== 'recipients' &&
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
        <>
          <Button
            label="Refresh"
            variant="secondary"
            icon={<Icon icon={ArrowPathIcon} size="sm" />}
            isDisabled={campaign.isFetching || statistics.isFetching || history.isFetching}
            onClick={async () => {
              const refreshed = await campaign.refetch();
              if (refreshed.isSuccess && refreshed.data.status !== 'DRAFT') {
                void statistics.refetch({ cancelRefetch: false });
                if (tab !== 'recipients') void history.refetch({ cancelRefetch: false });
                void queryClient.invalidateQueries({ queryKey: ['campaign-recipients', path] });
                void queryClient.invalidateQueries({ queryKey: ['campaign-failed-devices', path] });
              }
            }}
          />
          {canRetry && (
            <RetryFailedDevices
              key={path}
              path={path}
              failedDevices={failedDevices}
              retryHref={(id) => navigation.withContext(`/apps/${appId}/campaigns/${id}/results`)}
            />
          )}
        </>
      }
    >
      <HStack gap={2} wrap="wrap" vAlign="center">
        {navigation.fromLogs && <Link href={detailHref}>Campaign details</Link>}
        {campaign.data?.retry_source_id && (
          <Link
            href={navigation.withContext(
              `/apps/${appId}/campaigns/${campaign.data.retry_source_id}/results`,
            )}
          >
            Original delivery results
          </Link>
        )}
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
              <Grid columns={{ minWidth: 74, max: 3 }} gap={2}>
                {metrics.map((metric) => (
                  <VStack key={metric.key} gap={1}>
                    <Text weight="semibold">{metric.label}</Text>
                    <Text size="2xl" weight="bold">
                      {count(statistics.data.counts?.[metric.key])}
                    </Text>
                    <Text type="supporting" color="secondary">
                      Devices · {count(statistics.data.counts?.[metric.usersKey])} users
                    </Text>
                    <Text type="supporting" color="secondary">
                      {metric.note}
                    </Text>
                  </VStack>
                ))}
              </Grid>
              <Text color="secondary">
                Outcomes can overlap. {count(statistics.data.counts?.targeted_users)} users targeted
                · {count(statistics.data.counts?.opened_users)} users opened
              </Text>
            </VStack>
          )}
          <HStack gap={3} wrap="wrap" hAlign="between" vAlign="center">
            <SegmentedControl
              value={tab}
              label="Results view"
              onChange={(value) => {
                if (value === 'recipients' || value === 'deliveries' || value === 'reads') {
                  setTab(value);
                  setCursors([]);
                }
              }}
            >
              <SegmentedControlItem value="recipients" label="Recipients" />
              <SegmentedControlItem value="deliveries" label="Deliveries" />
              <SegmentedControlItem value="reads" label="Opens" />
            </SegmentedControl>
            {tab !== 'recipients' && (
              <Text color="secondary">
                Time zone: {Intl.DateTimeFormat().resolvedOptions().timeZone}
              </Text>
            )}
          </HStack>
          {tab === 'recipients' ? (
            <Recipients key={path} path={path} campaignId={campaignId} />
          ) : history.isPending ? (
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
              key={tab}
              aria-label={tab === 'deliveries' ? 'Delivery records' : 'Open records'}
              density="balanced"
              hasHover
              data={items}
              idKey="id"
              columns={tab === 'deliveries' ? deliveryColumns : openColumns}
            />
          )}
          <VStack gap={2}>
            {statistics.dataUpdatedAt > 0 && (
              <Text aria-live="polite" type="supporting" color="secondary">
                Statistics last checked {timestampFormatter.format(statistics.dataUpdatedAt)}
              </Text>
            )}
            <Collapsible
              trigger="A message arrived, but no receipt is shown?"
              defaultIsOpen={false}
            >
              <Text>
                Device reports depend on the recipient app. Check its session, API connection, and
                reporting of DELIVERED and OPENED events. A zero means the backend has not observed
                a receipt. Do not resend only to refresh these counts.
              </Text>
            </Collapsible>
          </VStack>
        </VStack>
      )}
    </PageFrame>
  );
}
