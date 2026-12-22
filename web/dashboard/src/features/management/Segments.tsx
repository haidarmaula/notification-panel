import { CreateAction, SubmitAction } from '../../components/ui/Actions';
import { UserGroupIcon } from '@heroicons/react/24/outline';
import { AlertDialog } from '@astryxdesign/core/AlertDialog';
import { Banner } from '@astryxdesign/core/Banner';
import { Button } from '@astryxdesign/core/Button';
import { Heading, Text } from '@astryxdesign/core/Text';
import { Link } from '@astryxdesign/core/Link';
import { EmptyState } from '@astryxdesign/core/EmptyState';
import { FormLayout } from '@astryxdesign/core/FormLayout';
import { Section } from '@astryxdesign/core/Section';
import { Selector } from '@astryxdesign/core/Selector';
import { Stack } from '@astryxdesign/core/Stack';
import {
  Table,
  TableBody,
  TableCell,
  TableHeader,
  TableHeaderCell,
  TableRow,
} from '@astryxdesign/core/Table';
import { TextArea } from '@astryxdesign/core/TextArea';
import { TextInput } from '@astryxdesign/core/TextInput';
import { VisuallyHidden } from '@astryxdesign/core/VisuallyHidden';
import { useEffect, useRef, useState, type FormEvent } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ApiError, data, errorMessage, request } from '../../lib/api/client';
import { useAuth } from '../../app/auth-context';
import { MAX_SEGMENT_CSV_BYTES, parseSegmentCsv } from './segment-csv';
import type { components } from '../../lib/api/generated/staff';
import { hasPageNavigation, useDirectoryFilter, usePage, useWrite } from './data-hooks';
import { Pager, QueryState, WriteFeedback } from './shared';
import { limitSearchTerm } from '../../components/ui/useSearchTerm';
import { useUnsaved } from '../../app/unsaved';
import { PageFrame } from '../../components/ui/PageFrame';
import { ListEmptyState } from '../../components/ui/ListEmptyState';
type Segment = components['schemas']['Segment'];
type Member = components['schemas']['Member'];
type User = components['schemas']['User'];
export default function Segments() {
  const { appId = '' } = useParams();
  const filter = useDirectoryFilter();
  const searchInput = useRef<HTMLInputElement>(null);
  const page = usePage<Segment>(`/apps/${appId}/segments`, { keyword: filter.keyword });
  const createHref = `/apps/${appId}/segments/new`;
  return (
    <PageFrame
      footer={hasPageNavigation(page) ? <Pager page={page} /> : undefined}
      title="Segments"
      description="Recipient groups whose members you manage manually."
      actions={<CreateAction label="Create segment" href={createHref} />}
    >
      <Stack width="100%" maxWidth={420}>
        <TextInput
          ref={searchInput}
          label="Search segments"
          type="search"
          placeholder="Name or segment ID"
          value={filter.keyword}
          onChange={filter.setKeyword}
          hasClear
        />
      </Stack>
      <QueryState query={{ ...page.query, isPending: page.isSettling || page.query.isPending }}>
        {page.query.data?.items.length ? (
          <Section padding={6}>
            <Table density="balanced" hasHover aria-label="Recipient segments">
              <TableHeader>
                <TableRow isHeaderRow>
                  <TableHeaderCell>Segment</TableHeaderCell>
                  <TableHeaderCell>Description</TableHeaderCell>
                  <TableHeaderCell>Type</TableHeaderCell>
                </TableRow>
              </TableHeader>
              <TableBody>
                {page.query.data.items.map((item) => (
                  <TableRow key={item.id}>
                    <TableCell>
                      <Link href={`/apps/${appId}/segments/${item.id}${filter.suffix}`}>
                        {item.name}
                      </Link>{' '}
                      <Text type="supporting" color="secondary">
                        #{item.id}
                      </Text>
                    </TableCell>
                    <TableCell>{item.description || '—'}</TableCell>
                    <TableCell>Manual</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </Section>
        ) : (
          <ListEmptyState
            icon={UserGroupIcon}
            title="No segments yet"
            description="Create a segment to group recipients for your campaigns."
            action={<CreateAction label="Create your first segment" href={createHref} />}
            filtered={
              filter.keyword.trim()
                ? {
                    title: 'No matching segments',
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
type ImportPreviewResponse = components['schemas']['SegmentImportPreviewResult'];
type ImportPreview = ImportPreviewResponse['data'];
// The segment API sends these domain conflicts as distinct 409 messages.
const segmentNameTaken = 'segment name already exists';
const segmentImportChanged = 'segment import matches changed; run the preview again';
const segmentReferenced = 'segment is still referenced';

type CsvSelection = {
  file: File;
  preview?: ImportPreview;
  error?: string;
  retryable?: boolean;
};

const previewCategories = [
  { value: 'matched', label: 'Matched' },
  { value: 'duplicates', label: 'Duplicate' },
  { value: 'not_found', label: 'Not found' },
] as const;

function CsvPreview({ preview }: { preview: ImportPreview }) {
  const [filter, setFilter] = useState('all');
  const [page, setPage] = useState(0);
  const rows = previewCategories
    .filter(({ value }) => filter === 'all' || value === filter)
    .flatMap(({ value, label }) => preview[value].map((id) => ({ id, status: label })));
  const pageSize = 20;
  const start = page * pageSize;
  return (
    <Stack gap={3}>
      {!preview.matched.length && (
        <Banner
          status="warning"
          title="No matching users"
          description="Check the External IDs or remove the file to create an empty segment."
        />
      )}
      <Selector
        label="Filter preview results"
        width="100%"
        options={[{ value: 'all', label: 'All results' }, ...previewCategories]}
        value={filter}
        onChange={(value) => {
          setFilter(value);
          setPage(0);
        }}
      />
      {!rows.length && <Text role="status">No rows match this filter.</Text>}
      {!!rows.length && (
        <Table density="balanced" aria-label="CSV import preview">
          <TableHeader>
            <TableRow isHeaderRow>
              <TableHeaderCell>External ID</TableHeaderCell>
              <TableHeaderCell>Result</TableHeaderCell>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.slice(start, start + pageSize).map(({ id, status }, index) => (
              <TableRow key={start + index}>
                <TableCell>
                  <Text wordBreak="break-all">{id}</Text>
                </TableCell>
                <TableCell>{status}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      {rows.length > pageSize && (
        <Stack direction="horizontal" gap={2} wrap="wrap" align="center">
          <Text role="status">
            {start + 1}–{Math.min(start + pageSize, rows.length)} of {rows.length}
          </Text>
          <Button
            type="button"
            variant="secondary"
            label="Previous"
            isDisabled={page === 0}
            onClick={() => setPage(page - 1)}
          />
          <Button
            type="button"
            variant="secondary"
            label="Next"
            isDisabled={start + pageSize >= rows.length}
            onClick={() => setPage(page + 1)}
          />
        </Stack>
      )}
    </Stack>
  );
}

export function SegmentEditor() {
  const { appId = '', segmentId } = useParams();
  return <SegmentForm key={`${appId}/${segmentId ?? 'new'}`} appId={appId} segmentId={segmentId} />;
}

function SegmentForm({ appId, segmentId }: { appId: string; segmentId?: string }) {
  const navigate = useNavigate();
  const client = useQueryClient();
  const operation = useWrite();
  const setDirty = useUnsaved();
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [nameError, setNameError] = useState('');
  const [confirmingDelete, setConfirmingDelete] = useState(false);
  const [confirmingImport, setConfirmingImport] = useState(false);
  const [csv, setCsv] = useState<CsvSelection>();
  const fileInput = useRef<HTMLInputElement>(null);
  const filePicker = useRef<HTMLButtonElement>(null);
  const nameInput = useRef<HTMLInputElement>(null);
  const auth = useAuth();
  const previewing = !!csv && !csv.preview && !csv.error;
  const matched = csv?.preview?.matched;
  const knownConflict = operation.status() === 409 ? operation.error() : '';
  const deletePending = confirmingDelete && operation.pending();
  const inlineConflict =
    knownConflict === segmentNameTaken || knownConflict === segmentImportChanged;
  const [csvRemoved, setCsvRemoved] = useState(false);
  useEffect(() => {
    if (nameError) nameInput.current?.focus();
  }, [nameError]);
  const loaded = useRef(false);
  const query = useQuery({
    queryKey: ['segment', appId, segmentId],
    queryFn: ({ signal }) => data<Segment>(`/apps/${appId}/segments/${segmentId}`, signal),
    enabled: !!segmentId,
  });
  const formQuery = {
    isPending: !!segmentId && query.isPending,
    isError: !!segmentId && query.isError,
    error: query.error,
    refetch: query.refetch,
  };
  useEffect(() => {
    if (query.data && !loaded.current) {
      loaded.current = true;
      setName(query.data.name);
      setDescription(query.data.description ?? '');
    }
  }, [query.data]);
  const destination = `/apps/${appId}/segments`;
  const { suffix } = useDirectoryFilter();
  async function previewFile(file: File) {
    setDirty(true);
    setCsvRemoved(false);
    setCsv({ file });
    try {
      if (file.size > MAX_SEGMENT_CSV_BYTES)
        throw new Error('Choose a CSV file that is 512 KiB or smaller.');
      const ids = parseSegmentCsv(await file.text());
      const { data: preview } = await request<ImportPreviewResponse>(
        `/bff/api${destination}/import-preview`,
        { method: 'POST', body: { external_ids: ids }, csrf: auth.csrf() },
      );
      setCsv({ file, preview });
    } catch (cause) {
      if (cause instanceof ApiError && cause.status === 401) {
        window.dispatchEvent(new Event('hello:session-expired'));
      }
      const retryable = cause instanceof ApiError && (cause.status === 0 || cause.status >= 500);
      setCsv({
        file,
        retryable,
        error: retryable
          ? 'The preview could not be loaded. Try again with the same file.'
          : cause instanceof ApiError
            ? errorMessage(cause)
            : cause instanceof Error
              ? cause.message
              : errorMessage(cause),
      });
    }
  }
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (operation.blocked() || nameError || !name.trim()) return;
    if (!segmentId && csv) {
      if (matched?.length) setConfirmingImport(true);
      return;
    }
    void save();
  }
  async function save() {
    const origin = window.location.pathname;
    const result = await operation.write<{ data: Segment }>(
      `${destination}${segmentId ? `/${segmentId}` : ''}`,
      segmentId ? 'PUT' : 'POST',
      {
        name: name.trim(),
        description: description.trim() || null,
        ...(!segmentId && matched?.length ? { external_ids: matched } : {}),
      },
    );
    setConfirmingImport(false);
    if (!result && operation.status() === 409 && operation.error() === segmentNameTaken) {
      setNameError('This segment name is already in use. Choose another name.');
    }
    if (
      !result &&
      csv &&
      operation.status() === 409 &&
      operation.error() === segmentImportChanged
    ) {
      setCsv({
        file: csv.file,
        retryable: true,
        error:
          'Some users changed after the preview. Check the file again to review the latest matches.',
      });
    }
    if (result) {
      setDirty(false);
      await client.invalidateQueries({ queryKey: ['directory', destination] });
      if (segmentId) await query.refetch();
      if (window.location.pathname === origin) navigate(`${destination}/${result.data.id}`);
    }
  }
  async function remove() {
    const origin = window.location.pathname;
    const result = await operation.write<{ success: boolean }>(
      `${destination}/${segmentId}`,
      'DELETE',
    );
    setConfirmingDelete(false);
    if (result) {
      setDirty(false);
      await client.invalidateQueries({ queryKey: ['directory', destination] });
      if (window.location.pathname === origin) navigate(`${destination}${suffix}`);
    }
  }
  return (
    <PageFrame
      title={segmentId ? name || 'Segment details' : 'Create segment'}
      back={{ label: 'Back to segments', href: `${destination}${suffix}` }}
      contentWidth={720}
    >
      <QueryState query={formQuery} loadingVariant="form">
        <Section padding={6}>
          <form onInput={() => setDirty(true)} onSubmit={submit}>
            <FormLayout>
              <TextInput
                ref={nameInput}
                label="Segment name"
                isRequired
                value={name}
                onChange={(value) => {
                  setName(value.slice(0, 255));
                  setNameError('');
                }}
                status={nameError ? { type: 'error', message: nameError } : undefined}
                isDisabled={operation.blocked()}
              />
              <TextArea
                label="Description"
                rows={3}
                value={description}
                onChange={setDescription}
                isDisabled={operation.blocked()}
              />
              {!segmentId && (
                <Stack gap={3}>
                  <Stack gap={1}>
                    <Heading level={2}>Import members</Heading>
                    <Text color="secondary">
                      Optional. Upload a CSV with an external_id column, up to 1,000 data rows and
                      512 KiB.
                    </Text>
                    <Text>
                      <Link
                        href="data:text/csv;charset=utf-8,external_id%0D%0A"
                        download="segment-members-template.csv"
                        hasUnderline
                      >
                        Download CSV template
                      </Link>
                    </Text>
                  </Stack>
                  <input
                    ref={fileInput}
                    type="file"
                    accept=".csv,text/csv"
                    hidden
                    onChange={(event) => {
                      const file = event.currentTarget.files?.[0];
                      event.currentTarget.value = '';
                      if (file) void previewFile(file);
                    }}
                  />
                  <Stack direction="horizontal" gap={2} wrap="wrap">
                    <Button
                      ref={filePicker}
                      type="button"
                      variant="secondary"
                      label={csv ? 'Replace CSV' : 'Choose CSV'}
                      isDisabled={operation.blocked()}
                      aria-disabled={previewing || undefined}
                      onClick={() => {
                        if (!previewing) fileInput.current?.click();
                      }}
                    />
                    {csv && (
                      <Button
                        type="button"
                        variant="ghost"
                        label="Remove CSV"
                        isDisabled={previewing || operation.blocked()}
                        onClick={() => {
                          filePicker.current?.focus();
                          setCsv(undefined);
                          setCsvRemoved(true);
                        }}
                      />
                    )}
                  </Stack>
                  {csv && (
                    <Text color="secondary" wordBreak="break-all">
                      {csv.file.name}
                    </Text>
                  )}
                  <Text role="status" aria-atomic="true" weight="semibold">
                    {previewing && 'Checking External IDs…'}
                    {csv?.preview &&
                      `${csv.preview.matched.length} matched · ${csv.preview.duplicates.length} duplicate · ${csv.preview.not_found.length} not found`}
                    {csvRemoved && 'CSV removed.'}
                  </Text>
                  <VisuallyHidden role="status" aria-atomic="true">
                    {csv?.error && `Unable to preview CSV. ${csv.error}`}
                  </VisuallyHidden>
                  {csv?.error && (
                    <Banner status="error" title="Unable to preview CSV" description={csv.error} />
                  )}
                  {csv?.retryable && (
                    <Stack direction="horizontal">
                      <Button
                        type="button"
                        variant="secondary"
                        label="Retry preview"
                        onClick={() => {
                          filePicker.current?.focus();
                          void previewFile(csv.file);
                        }}
                      />
                    </Stack>
                  )}
                  {csv?.preview && <CsvPreview preview={csv.preview} />}
                </Stack>
              )}
              {knownConflict === segmentReferenced ? (
                <Banner
                  role="alert"
                  status="error"
                  title="This segment is used by a campaign"
                  description="The segment and its members are still in place. If the campaign is a draft, remove the segment from its audience and try again."
                />
              ) : (
                !inlineConflict && <WriteFeedback operation={operation} />
              )}
              <Stack
                direction="horizontal"
                gap={2}
                wrap="wrap"
                paddingBlockStart={csv?.preview ? 4 : undefined}
              >
                <SubmitAction
                  label={
                    operation.pending() && !deletePending
                      ? 'Saving…'
                      : matched?.length
                        ? 'Review and save'
                        : 'Save segment'
                  }

                  isLoading={operation.pending() && !deletePending}
                  isDisabled={
                    operation.blocked() || !!nameError || (!segmentId && !!csv && !matched?.length)
                  }
                />
                {segmentId && (
                  <Button
                    label="Delete segment"
                    type="button"
                    variant="destructive"
                    onClick={() => setConfirmingDelete(true)}
                    isDisabled={operation.blocked()}
                  />
                )}
              </Stack>
            </FormLayout>
          </form>
        </Section>
        {segmentId && <SegmentMembers />}
      </QueryState>
      <AlertDialog
        isOpen={confirmingImport}
        onOpenChange={(open) => {
          if (!open && !operation.pending()) setConfirmingImport(false);
        }}
        title="Create segment with imported members?"
        description={`${matched?.length ?? 0} matching users will be added. Duplicate rows and External IDs that were not found will be skipped.`}
        actionLabel="Create segment"
        actionVariant="primary"
        isActionLoading={operation.pending()}
        onAction={() => void save()}
      />
      <AlertDialog
        isOpen={confirmingDelete}
        onOpenChange={(open) => {
          if (!open && !operation.pending()) setConfirmingDelete(false);
        }}
        title={`Delete segment “${query.data?.name ?? ''}”?`}
        description="This permanently deletes the segment and removes all its memberships. Users stay in the application."
        actionLabel="Delete segment"
        isActionLoading={deletePending}
        onAction={() => void remove()}
      />
    </PageFrame>
  );
}
function SegmentMembers() {
  const { appId = '', segmentId = '' } = useParams();
  const operation = useWrite();
  const client = useQueryClient();
  const [adding, setAdding] = useState(false);
  const [memberSearch, setMemberSearch] = useState('');
  const [removing, setRemoving] = useState<Member | null>(null);
  const path = `/apps/${appId}/segments/${segmentId}/members`;
  const members = usePage<Member>(path);
  const users = usePage<User>(`/apps/${appId}/users`, { enabled: adding, keyword: memberSearch });
  async function change(id: string, add: boolean) {
    const result = await operation.write<{ success: boolean }>(
      `${path}/${id}`,
      add ? 'PUT' : 'DELETE',
    );
    if (result) {
      await client.invalidateQueries({ queryKey: ['directory', path] });
      if (add) {
        requestAnimationFrame(() => {
          const picker = document.getElementById('segment-member-picker');
          const next = picker?.querySelector<HTMLButtonElement>('button:not([disabled])');
          (next ?? document.getElementById('segment-picker-toggle'))?.focus();
        });
      }
    }
  }
  async function removeMember(member: Member) {
    await change(member.user_id, false);
    setRemoving(null);
  }
  return (
    <Section padding={6}>
      <Stack gap={4}>
        <Stack direction="horizontal" gap={2} wrap="wrap" align="center">
          <Heading level={2}>Segment members</Heading>
          <Button
            id="segment-picker-toggle"
            label={adding ? 'Close picker' : 'Add member'}
            aria-expanded={adding}
            aria-controls="segment-member-picker"
            onClick={() => setAdding((value) => !value)}
          />
        </Stack>
        <Text>
          Segment members are not the same as devices eligible at delivery time. A user may have
          several devices.
        </Text>
        <WriteFeedback operation={operation} />
        <QueryState query={members.query}>
          {members.query.data?.items.length ? (
            <Table density="balanced" hasHover aria-label="Segment members">
              <TableHeader>
                <TableRow isHeaderRow>
                  <TableHeaderCell>User</TableHeaderCell>
                  <TableHeaderCell>External ID</TableHeaderCell>
                  <TableHeaderCell>Action</TableHeaderCell>
                </TableRow>
              </TableHeader>
              <TableBody>
                {members.query.data.items.map((item) => (
                  <TableRow key={item.user_id}>
                    <TableCell>{item.name || `User #${item.user_id}`}</TableCell>
                    <TableCell>{item.external_id}</TableCell>
                    <TableCell>
                      <Button
                        label={`Remove ${item.name || item.user_id}`}
                        variant="secondary"
                        size="sm"
                        isDisabled={operation.blocked()}
                        onClick={() => setRemoving(item)}
                      />
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          ) : (
            <EmptyState
              title="No members in this segment"
              description="Add users from this application to include them."
              isCompact
            />
          )}
          <Pager page={members} />
        </QueryState>
        {adding && (
          <Section variant="muted" padding={6} id="segment-member-picker">
            <Stack gap={2}>
              <Heading level={3}>Select a user from this application</Heading>
              <TextInput
                label="Search users to add"
                type="search"
                placeholder="Name, external ID, or user ID"
                value={memberSearch}
                onChange={(value) => setMemberSearch(limitSearchTerm(value))}
                hasClear
              />
              <QueryState
                query={{ ...users.query, isPending: users.isSettling || users.query.isPending }}
              >
                {users.query.data?.items.length ? (
                  users.query.data.items.map((user) => {
                    // Intentionally page-local: the server is authoritative for
                    // membership across pages; cross-page duplicates surface as its 409 banner.
                    const alreadyMember =
                      members.query.data?.items.some((member) => member.user_id === user.id) ??
                      false;
                    return (
                      <Stack
                        key={user.id}
                        direction="horizontal"
                        gap={2}
                        align="center"
                        justify="between"
                      >
                        <Stack direction="horizontal" gap={1} align="center">
                          <Text>{user.name || user.external_id}</Text>
                          <Text type="supporting" color="secondary">
                            #{user.id}
                          </Text>
                        </Stack>
                        <Button
                          label={`Add ${user.name || user.external_id}`}
                          size="sm"
                          variant="secondary"
                          isDisabled={operation.blocked() || alreadyMember}
                          onClick={() => void change(user.id, true)}
                        />
                      </Stack>
                    );
                  })
                ) : (
                  <Text>
                    {memberSearch.trim() ? 'No matching users.' : 'No users are available.'}
                  </Text>
                )}
                <Pager page={users} />
              </QueryState>
            </Stack>
          </Section>
        )}
      </Stack>
      <AlertDialog
        isOpen={removing !== null}
        onOpenChange={(open) => {
          if (!open) setRemoving(null);
        }}
        title={
          removing
            ? `Remove ${removing.name || `User #${removing.user_id}`} from this segment?`
            : 'Remove member'
        }
        description="The user stays in the application; only this segment membership is removed."
        actionLabel="Remove member"
        isActionLoading={operation.pending()}
        onAction={() => {
          if (removing) void removeMember(removing);
        }}
      />
    </Section>
  );
}
