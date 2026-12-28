import { Heading, Text } from '@astryxdesign/core/Text';
import { Link } from '@astryxdesign/core/Link';
import { TextInput } from '@astryxdesign/core/TextInput';
import { EmptyState } from '@astryxdesign/core/EmptyState';
import { Grid } from '@astryxdesign/core/Grid';
import { MetadataList, MetadataListItem } from '@astryxdesign/core/MetadataList';
import { Section } from '@astryxdesign/core/Section';
import { Stack } from '@astryxdesign/core/Stack';
import {
  Table,
  TableBody,
  TableCell,
  TableHeader,
  TableHeaderCell,
  TableRow,
} from '@astryxdesign/core/Table';
import { useParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { data } from '../../lib/api/client';
import type { components } from '../../lib/api/generated/staff';
import { PageFrame } from '../../components/ui/PageFrame';
import { ListEmptyState } from '../../components/ui/ListEmptyState';
import { Status } from '../../components/ui/Feedback';
import { date, hasPageNavigation, useDirectoryFilter, usePage } from './data-hooks';
import { Pager, QueryState } from './shared';
type User = components['schemas']['User'];
type Device = components['schemas']['Device'];
type AudienceSummary = components['schemas']['AudienceSummary'];
const count = new Intl.NumberFormat('en-GB');
const audienceMetrics = [
  { key: 'total_users', label: 'Total users' },
  { key: 'users_with_active_devices', label: 'Users with active devices' },
  { key: 'active_devices', label: 'Active devices' },
] as const;

export default function Audience() {
  const { appId = '' } = useParams();
  const filter = useDirectoryFilter();
  const searchInput = useRef<HTMLInputElement>(null);
  const page = usePage<User>(`/apps/${appId}/users`, { keyword: filter.keyword });
  const summary = useQuery({
    queryKey: ['audience-summary', appId, page.term],
    queryFn: ({ signal }) => {
      const search = page.term ? `?${new URLSearchParams({ q: page.term })}` : '';
      return data<AudienceSummary>(`/apps/${appId}/users/summary${search}`, signal);
    },
    placeholderData: (previous, previousQuery) =>
      previousQuery?.queryKey[1] === appId ? previous : undefined,
  });
  const showMatchingCount = page.term && !page.isSettling && !summary.isPlaceholderData;
  return (
    <PageFrame
      footer={hasPageNavigation(page) ? <Pager page={page} /> : undefined}
      title="Users and devices"
      description="Review users and devices in the selected application."
      actions={
        <Link href={`/apps/${appId}/segments`} isStandalone>
          Manage segments
        </Link>
      }
    >
      {summary.isError ? (
        <Stack gap={2} hAlign="start">
          <Text color="secondary" role="status">
            Audience counts are unavailable.
          </Text>
          <Button
            label="Retry counts"
            variant="secondary"
            size="sm"
            onClick={() => void summary.refetch()}
          />
        </Stack>
      ) : (
        <Stack gap={2}>
          <Grid columns={{ minWidth: 190, max: 3 }} gap={4} aria-label="Audience summary">
            {audienceMetrics.map(({ key, label }) => (
              <Stack key={key} gap={1}>
                <Text type="supporting" color="secondary">
                  {label}
                </Text>
                <Text size="2xl" weight="semibold">
                  {summary.data ? count.format(summary.data[key]) : '—'}
                </Text>
              </Stack>
            ))}
          </Grid>
          <Text type="supporting" color="secondary">
            Active devices have an active registration.
          </Text>
        </Stack>
      )}
      <Stack width="100%" maxWidth={420}>
        <TextInput
          ref={searchInput}
          label="Search users"
          type="search"
          placeholder="Name, external ID, or user ID"
          value={filter.keyword}
          onChange={filter.setKeyword}
          hasClear
        />
        {showMatchingCount && summary.data && !summary.isError && (
          <Text type="supporting" color="secondary" role="status">
            {count.format(summary.data.matching_users)}{' '}
            {summary.data.matching_users === 1 ? 'matching user' : 'matching users'}
          </Text>
        )}
      </Stack>
      <QueryState query={{ ...page.query, isPending: page.isSettling || page.query.isPending }}>
        {page.query.data?.items.length ? (
          <Section padding={6}>
            <Table density="balanced" hasHover aria-label="Application users">
              <TableHeader>
                <TableRow isHeaderRow>
                  <TableHeaderCell>User</TableHeaderCell>
                  <TableHeaderCell>Status</TableHeaderCell>
                </TableRow>
              </TableHeader>
              <TableBody>
                {page.query.data.items.map((item) => (
                  <TableRow key={item.id}>
                    <TableCell>
                      <Stack gap={1}>
                        <Link href={`/apps/${appId}/audience/${item.id}${filter.suffix}`}>
                          {item.name || `User #${item.id}`}
                        </Link>
                        <Text type="supporting" color="secondary">
                          {item.name && `#${item.id} · `}External ID: {item.external_id}
                        </Text>
                      </Stack>
                    </TableCell>
                    <TableCell>
                      <Status value={item.status} />
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </Section>
        ) : (
          <ListEmptyState
            icon={UsersIcon}
            title="No users available"
            description="Users appear after syncing through the application integration."
            action={<Button label="View API reference" variant="secondary" href="/docs/" />}
            filtered={
              filter.keyword.trim()
                ? {
                    title: 'No matching users',
                    description: 'Try a different name or ID.',
                    onClear: () => {
                      page.setCursors(() => []);
                      filter.setKeyword('');
                      searchInput.current?.focus();
                    },
                  }
                : undefined
            }
            onFirstPage={page.cursors().length ? () => page.setCursors(() => []) : undefined}
          />
        )}
      </QueryState>
    </PageFrame>
  );
}
export function UserDetail() {
  const { appId = '', userId = '' } = useParams();
  const { suffix } = useDirectoryFilter();
  const user = useQuery({
    queryKey: ['user', appId, userId],
    queryFn: ({ signal }) => data<User>(`/apps/${appId}/users/${userId}`, signal),
  });
  const devices = usePage<Device>(`/apps/${appId}/users/${userId}/devices`);
  return (
    <PageFrame
      title={user.data?.name || user.data?.external_id || 'User details'}
      back={{ label: 'Back to users', href: `/apps/${appId}/audience${suffix}` }}
    >
      <QueryState query={user}>
        <Section padding={6}>
          <Stack gap={4}>
            <MetadataList label={{ position: 'start' }}>
              <MetadataListItem label="Email">
                {user.data?.email || 'Email unavailable'}
              </MetadataListItem>
              <MetadataListItem label="External ID">{user.data?.external_id}</MetadataListItem>
              <MetadataListItem label="Status">
                <Status value={user.data?.status ?? 'UNKNOWN'} />
              </MetadataListItem>
            </MetadataList>
            <Heading level={2}>Registered devices</Heading>
            <Text>
              An active status indicates an active registration. It does not mean the device is
              online or will receive a message.
            </Text>
            <QueryState query={devices.query}>
              {devices.query.data?.items.length ? (
                <Table density="balanced" hasHover aria-label="Registered devices">
                  <TableHeader>
                    <TableRow isHeaderRow>
                      <TableHeaderCell>Device</TableHeaderCell>
                      <TableHeaderCell>Platform</TableHeaderCell>
                      <TableHeaderCell>Registration</TableHeaderCell>
                      <TableHeaderCell>Last seen</TableHeaderCell>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {devices.query.data.items.map((item) => (
                      <TableRow key={item.id}>
                        <TableCell>#{item.id}</TableCell>
                        <TableCell>{item.platform}</TableCell>
                        <TableCell>
                          <Status value={item.is_active ? 'ACTIVE' : 'INACTIVE'} />
                        </TableCell>
                        <TableCell>{date(item.last_seen_at)}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              ) : (
                <EmptyState
                  title="No devices registered"
                  description="This user has no registered devices."
                  isCompact
                />
              )}
              <Pager page={devices} />
            </QueryState>
          </Stack>
        </Section>
      </QueryState>
    </PageFrame>
  );
}
import { useRef } from 'react';
import { UsersIcon } from '@heroicons/react/24/outline';
import { Button } from '@astryxdesign/core/Button';
