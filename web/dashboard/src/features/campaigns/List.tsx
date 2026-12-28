import { CreateAction } from '../../components/ui/Actions';
import { useRef, useState, type FormEvent } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { MegaphoneIcon } from '@heroicons/react/24/outline';
import { Button } from '@astryxdesign/core/Button';
import { Collapsible } from '@astryxdesign/core/Collapsible';
import { Grid } from '@astryxdesign/core/Grid';
import { Heading } from '@astryxdesign/core/Heading';
import { useMediaQuery } from '@astryxdesign/core/hooks';
import { Link } from '@astryxdesign/core/Link';
import { Layout, LayoutContent, LayoutFooter, LayoutHeader } from '@astryxdesign/core/Layout';
import { HStack, VStack } from '@astryxdesign/core/Stack';
import { Selector } from '@astryxdesign/core/Selector';
import { Table, proportional, pixel } from '@astryxdesign/core/Table';
import { Text } from '@astryxdesign/core/Text';
import { TextInput } from '@astryxdesign/core/TextInput';
import { data } from '../../lib/api/client';
import type { CampaignSummary, Page } from '../../lib/api/types';
import { Failure, Loading, Status } from '../../components/ui/Feedback';
import { ListEmptyState } from '../../components/ui/ListEmptyState';

import { usePageFocus } from '../../components/ui/usePageFocus';
import { limitSearchTerm, useSearchTerm } from '../../components/ui/useSearchTerm';
import { campaignNavigation } from './navigation';
import { CampaignReport } from './CampaignReport';

const deliveryStatuses = [
  { value: 'QUEUED', label: 'Queued' },
  { value: 'PROCESSING', label: 'Processing' },
  { value: 'COMPLETED', label: 'Completed' },
  { value: 'FAILED', label: 'Failed' },
];
const campaignStatuses = [
  { value: 'DRAFT', label: 'Draft' },
  { value: 'SCHEDULED', label: 'Scheduled' },
  ...deliveryStatuses,
  { value: 'CANCELLED', label: 'Cancelled' },
];
const archiveOptions = [
  { value: 'unarchived', label: 'Unarchived campaigns' },
  { value: 'archived', label: 'Archived campaigns' },
];
const lastUpdated = new Intl.DateTimeFormat('en-GB', { dateStyle: 'medium', timeStyle: 'short' });
const userCount = new Intl.NumberFormat('en-GB');

const campaignIdPattern = /^[1-9][0-9]{0,18}$/;
const maxCampaignId = 9223372036854775807n;

export default function Campaigns({ results = false }: { results?: boolean }) {
  usePageFocus();
  const compact = useMediaQuery('(width < 900px)');
  const { appId = '' } = useParams();
  const navigate = useNavigate();
  const [search, setSearch] = useSearchParams();
  const searchInput = useRef<HTMLInputElement>(null);
  const navigation = campaignNavigation(appId, search, results);
  const options = [
    { value: 'all', label: 'All statuses' },
    ...(results ? deliveryStatuses : campaignStatuses),
  ];
  const keyword = limitSearchTerm(search.get('q') ?? '');
  const { term, isSettling } = useSearchTerm(keyword);
  const status = options.find((option) => option.value === search.get('status'))?.value ?? 'all';
  const archived = results && search.get('archive') === 'archived';
  const [lookup, setLookup] = useState('');
  const [lookupError, setLookupError] = useState('');
  const cursors =
    typeof search.get('pages') === 'string' &&
    (search.get('pages')?.length ?? 0) < 2000 &&
    /^[1-9][0-9]*(,[1-9][0-9]*)*$/.test(search.get('pages') ?? '')
      ? (search.get('pages') ?? '').split(',')
      : [];
  const setCursors = (value: string[]) =>
    setSearch((current) => {
      const next = new URLSearchParams(current);
      if (value.length) next.set('pages', value.join(','));
      else next.delete('pages');
      return next;
    });
  function updateFilter(key: 'q' | 'status' | 'archive', value: string) {
    setSearch(
      (current) => {
        const next = new URLSearchParams(current);
        if (value && value !== (key === 'q' ? '' : key === 'status' ? 'all' : 'unarchived'))
          next.set(key, value);
        else next.delete(key);
        next.delete('pages');
        return next;
      },
      { replace: true },
    );
  }
  const after = cursors.at(-1);
  const params = new URLSearchParams({ limit: '20' });
  if (after) params.set('after_id', after);
  if (term) params.set('q', term);
  if (status !== 'all') params.set('status', status);
  if (results) {
    params.set('delivery_only', 'true');
    params.set('archive', archived ? 'archived' : 'unarchived');
  }
  const query = useQuery({
    queryKey: ['campaigns', appId, params.toString()],
    enabled: !isSettling,
    queryFn: ({ signal }) =>
      data<Page<CampaignSummary>>(`/apps/${appId}/campaigns?${params}`, signal),
  });
  const destination = (id: string) =>
    navigation.withContext(`/apps/${appId}/campaigns/${id}${results ? '/results' : ''}`);
  const rows = (query.data?.items ?? []) as (CampaignSummary & Record<string, unknown>)[];

  const filtered = !!term || status !== 'all';
  const loading = isSettling || query.isPending;
  const hasPagination = !loading && !query.isError && (rows.length > 0 || cursors.length > 0);

  function openCampaign(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const id = lookup.trim();
    if (!id) {
      setLookupError('Enter a campaign ID.');
      return;
    }
    if (!campaignIdPattern.test(id)) {
      setLookupError('Enter 1 to 19 digits without a leading zero.');
      return;
    }
    if (BigInt(id) > maxCampaignId) {
      setLookupError(`Enter a campaign ID of ${maxCampaignId} or less.`);
      return;
    }
    navigate(destination(id));
  }

  return (
    <Layout
      height="fill"
      padding={6}
      header={
        <LayoutHeader role="region" label="Page header">
          <HStack gap={4} wrap="wrap" hAlign="between" vAlign="center">
            <VStack gap={1}>
              <Heading level={1}>{results ? 'Delivery logs' : 'Campaigns'}</Heading>
              <Text color="secondary">
                {results
                  ? 'Review delivery status and open records for campaigns submitted for sending.'
                  : 'Manage campaign drafts, schedules, and delivery results.'}
              </Text>
            </VStack>
            {!results && (
              <HStack gap={2} wrap="wrap">
                <CampaignReport key={appId} appId={appId} />
                <CreateAction
                  label="Create campaign"
                  href={navigation.withContext(`/apps/${appId}/campaigns/new`)}
                />
              </HStack>
            )}
          </HStack>
        </LayoutHeader>
      }
      footer={
        hasPagination ? (
          <LayoutFooter hasDivider role="region" label="Page footer">
            <HStack gap={3} wrap="wrap" hAlign="between" vAlign="center">
              <Text>Page {cursors.length + 1}</Text>
              <HStack gap={2}>
                <Button
                  label="Previous"
                  variant="secondary"
                  size="sm"
                  isDisabled={!cursors.length || query.isFetching}
                  onClick={() => setCursors(cursors.slice(0, -1))}
                />
                <Button
                  label="Next"
                  variant="secondary"
                  size="sm"
                  isDisabled={!query.data?.next_after_id || query.isFetching}
                  onClick={() => {
                    const cursor = query.data?.next_after_id;
                    if (cursor) setCursors([...cursors, cursor]);
                  }}
                />
              </HStack>
            </HStack>
          </LayoutFooter>
        ) : undefined
      }
    >
      <LayoutContent>
        <VStack gap={4}>
          <VStack width="100%" maxWidth={results ? 640 : 420}>
            <Grid
              columns={{ minWidth: results ? 192 : 150, max: results ? 3 : 2 }}
              columnGap={3}
              rowGap={3}
            >
              <TextInput
                ref={searchInput}
                label="Search campaigns"
                type="search"
                value={keyword}
                onChange={(value) => updateFilter('q', limitSearchTerm(value))}
                placeholder="Search by title"
                width="100%"
                hasClear
              />
              <Selector
                label="Status"
                options={options}
                width="100%"
                value={status}
                onChange={(value) => updateFilter('status', value)}
              />
              {results && (
                <Selector
                  label="Campaign archive"
                  options={archiveOptions}
                  width="100%"
                  value={archived ? 'archived' : 'unarchived'}
                  onChange={(value) => updateFilter('archive', value)}
                />
              )}
            </Grid>
          </VStack>
          <HStack gap={4} wrap="wrap" hAlign="start" vAlign="center">
            <Collapsible
              trigger={
                <Text type="supporting" color="secondary">
                  Open by campaign ID
                </Text>
              }
              defaultIsOpen={false}
            >
              <form onSubmit={openCampaign}>
                <HStack gap={2} wrap="wrap" vAlign="end">
                  <TextInput
                    label="Open by campaign ID"
                    type="text"
                    inputMode="numeric"
                    enterKeyHint="go"
                    value={lookup}
                    onChange={(value) => {
                      setLookup(value);
                      setLookupError('');
                    }}
                    placeholder="Example: 13"
                    isRequired
                    status={lookupError ? { type: 'error', message: lookupError } : undefined}
                  />
                  <Button label="Open" variant="secondary" type="submit" />
                </HStack>
              </form>
            </Collapsible>
          </HStack>
          {loading ? (
            <Loading rows={5} />
          ) : query.isError ? (
            <Failure error={query.error} retry={() => void query.refetch()} />
          ) : rows.length === 0 ? (
            <ListEmptyState
              icon={MegaphoneIcon}
              title={
                archived
                  ? 'No archived delivery logs'
                  : results
                    ? 'No delivery activity yet'
                    : 'Start with your first message'
              }
              description={
                archived
                  ? 'Delivery logs appear here when their campaigns are archived.'
                  : results
                    ? 'Campaigns appear here after they are submitted for delivery.'
                    : 'Create a draft, choose recipients, then review before sending.'
              }
              action={
                archived ? (
                  <Button
                    label="Show unarchived campaigns"
                    variant="secondary"
                    onClick={() => updateFilter('archive', 'unarchived')}
                  />
                ) : results ? (
                  <Button
                    label="View campaigns"
                    variant="secondary"
                    href={`/apps/${appId}/campaigns`}
                  />
                ) : (
                  <CreateAction
                    label="Create your first campaign"
                    href={navigation.withContext(`/apps/${appId}/campaigns/new`)}
                  />
                )
              }
              filtered={
                filtered
                  ? {
                      title: 'No matching campaigns',
                      description: 'Try a different title or status.',
                      onClear: () => {
                        setSearch(archived ? { archive: 'archived' } : {}, { replace: true });
                        searchInput.current?.focus();
                      },
                    }
                  : undefined
              }
              onFirstPage={cursors.length ? () => setCursors([]) : undefined}
            />
          ) : (
            <Table
              density="balanced"
              hasHover
              data={rows}
              idKey="id"

              columns={[
                {
                  key: 'title',
                  width: proportional(3, { minWidth: 160 }),
                  header: 'Campaign',
                  renderCell: (item) => (
                    <VStack gap={1}>
                      <Link href={destination(item.id)}>{item.title}</Link>
                      <Text type="supporting" color="secondary">
                        Campaign #{item.id}
                      </Text>
                      {results && item.updated_at && (
                        <Text type="supporting" color="secondary">
                          Updated {lastUpdated.format(new Date(item.updated_at))}
                        </Text>
                      )}
                      {results && compact && (
                        <Text type="supporting" color="secondary">
                          Targeted users ·{' '}
                          {item.targeted_users == null
                            ? '—'
                            : userCount.format(item.targeted_users)}
                        </Text>
                      )}
                    </VStack>
                  ),
                },
                ...(results && !compact
                  ? [
                      {
                        key: 'targeted_users',
                        width: pixel(176),
                        header: 'Targeted users',
                        renderCell: (item: CampaignSummary) =>
                          item.targeted_users == null ? '—' : userCount.format(item.targeted_users),
                      },
                    ]
                  : []),
                {
                  key: 'status',
                  width: pixel(154),
                  header: 'Status',
                  renderCell: (item) => <Status value={item.status} />,
                },
              ]}
            />
          )}
        </VStack>
      </LayoutContent>
    </Layout>
  );
}
