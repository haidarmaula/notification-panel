import { AndroidNotificationPreview } from '../campaigns/AndroidNotificationPreview';
import { CreateAction, SubmitAction } from '../../components/ui/Actions';
import { AlertDialog } from '@astryxdesign/core/AlertDialog';
import { Banner } from '@astryxdesign/core/Banner';
import { Button } from '@astryxdesign/core/Button';
import { CheckboxInput } from '@astryxdesign/core/CheckboxInput';
import { DocumentDuplicateIcon } from '@heroicons/react/24/outline';
import { FormLayout } from '@astryxdesign/core/FormLayout';
import { Grid } from '@astryxdesign/core/Grid';
import { Heading, Text } from '@astryxdesign/core/Text';
import { Link } from '@astryxdesign/core/Link';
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
import { TextArea } from '@astryxdesign/core/TextArea';
import { TextInput } from '@astryxdesign/core/TextInput';
import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { data } from '../../lib/api/client';
import type { Application } from '../../lib/api/types';
import type { components } from '../../lib/api/generated/staff';
import { hasPageNavigation, usePage, useWrite } from './data-hooks';
import { Pager, QueryState, WriteFeedback } from './shared';
import { useUnsaved } from '../../app/unsaved';
import { PageFrame } from '../../components/ui/PageFrame';
import { ListEmptyState } from '../../components/ui/ListEmptyState';
import { Status } from '../../components/ui/Feedback';
type Template = components['schemas']['Template'];
const byteLength = (value: string) => new TextEncoder().encode(value).length;
const startDraftLabel = 'Start campaign draft';
const templateReferenced = 'template is still referenced';

function draftFromTemplate(appId: string, templateId: string) {
  return `/apps/${appId}/campaigns/new?template=${templateId}`;
}

// Truncate on code point boundaries so a multibyte character is never split.
function truncateToBytes(value: string, maxBytes: number) {
  if (byteLength(value) <= maxBytes) return value;
  let result = '';
  let used = 0;
  for (const character of value) {
    const size = byteLength(character);
    if (used + size > maxBytes) break;
    result += character;
    used += size;
  }
  return result;
}
export default function Templates() {
  const { appId = '' } = useParams();
  const page = usePage<Template>(`/apps/${appId}/templates`);
  const createHref = `/apps/${appId}/templates/new`;
  return (
    <PageFrame
      footer={hasPageNavigation(page) ? <Pager page={page} /> : undefined}
      title="Templates"
      description="Start a campaign draft with a saved title and message."
      actions={<CreateAction label="Create template" href={createHref} />}
    >
      <QueryState query={page.query}>
        {page.query.data?.items.length ? (
          <Section padding={6}>
            <Table density="balanced" hasHover aria-label="Message templates">
              <TableHeader>
                <TableRow isHeaderRow>
                  <TableHeaderCell>Template</TableHeaderCell>
                  <TableHeaderCell>Message title</TableHeaderCell>
                  <TableHeaderCell>Status</TableHeaderCell>
                  <TableHeaderCell>Action</TableHeaderCell>
                </TableRow>
              </TableHeader>
              <TableBody>
                {page.query.data.items.map((item) => (
                  <TableRow key={item.id}>
                    <TableCell>
                      <Link href={`/apps/${appId}/templates/${item.id}`}>{item.name}</Link>{' '}
                      <Text type="supporting" color="secondary">
                        #{item.id}
                      </Text>
                    </TableCell>
                    <TableCell>{item.title_template}</TableCell>
                    <TableCell>
                      <Status value={item.is_active ? 'ACTIVE' : 'INACTIVE'} />
                    </TableCell>
                    <TableCell>
                      {item.is_active && (
                        <Link href={draftFromTemplate(appId, item.id)}>{startDraftLabel}</Link>
                      )}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </Section>
        ) : (
          <ListEmptyState
            icon={DocumentDuplicateIcon}
            title="No templates yet"
            description="Create a template to reuse message content."
            action={<CreateAction label="Create your first template" href={createHref} />}
            onFirstPage={page.cursors().length ? () => page.setCursors(() => []) : undefined}
          />
        )}
      </QueryState>
    </PageFrame>
  );
}
export function TemplateEditor() {
  const { appId = '', templateId } = useParams();
  const navigate = useNavigate();
  const client = useQueryClient();
  const operation = useWrite();
  const setDirty = useUnsaved();
  const application = useQuery({
    queryKey: ['application', appId],
    queryFn: ({ signal }) => data<Application>(`/apps/${appId}`, signal),
    enabled: Boolean(appId),
  });
  const [name, setName] = useState('');
  const [title, setTitle] = useState('');
  const [body, setBody] = useState('');
  const [active, setActive] = useState(true);
  const [confirmingDelete, setConfirmingDelete] = useState(false);
  const [writeIntent, setWriteIntent] = useState<'save' | 'delete'>('save');
  const activeInput = useRef<HTMLInputElement>(null);
  const deletePending = confirmingDelete && operation.pending();
  const deleteConflict = operation.status() === 409 && operation.error() === templateReferenced;
  const nameBytes = useMemo(() => byteLength(name), [name]);
  const titleBytes = useMemo(() => byteLength(title), [title]);
  const bodyBytes = useMemo(() => byteLength(body), [body]);
  const loaded = useRef(false);
  const destination = `/apps/${appId}/templates`;
  const templateKey = ['template', appId, templateId];
  const query = useQuery({
    queryKey: templateKey,
    queryFn: ({ signal }) => data<Template>(`${destination}/${templateId}`, signal),
    enabled: !!templateId,
  });
  const formQuery = {
    isPending: !!templateId && query.isPending,
    isError: !!templateId && query.isError,
    error: query.error,
    refetch: query.refetch,
  };
  useEffect(() => {
    if (query.data && !loaded.current) {
      loaded.current = true;
      setName(query.data.name);
      setTitle(query.data.title_template);
      setBody(query.data.body_template);
      setActive(query.data.is_active);
    }
  }, [query.data]);
  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setWriteIntent('save');
    const origin = window.location.pathname;
    const result = await operation.write<{ data: Template }>(
      `${destination}${templateId ? `/${templateId}` : ''}`,
      templateId ? 'PUT' : 'POST',
      { name: name.trim(), title_template: title, body_template: body, is_active: active },
    );
    if (result) {
      setDirty(false);
      client.setQueryData(['template', appId, result.data.id], result.data);
      await client.invalidateQueries({ queryKey: ['directory', destination] });
      if (window.location.pathname === origin) navigate(destination);
    }
  }
  async function remove() {
    if (!templateId) return;
    setWriteIntent('delete');
    const origin = window.location.pathname;
    const result = await operation.write(`${destination}/${templateId}`, 'DELETE');
    setConfirmingDelete(false);
    if (result) {
      setDirty(false);
      client.removeQueries({ queryKey: templateKey, exact: true });
      await client.invalidateQueries({ queryKey: ['directory', destination] });
      if (window.location.pathname === origin) navigate(destination);
    }
  }
  return (
    <PageFrame
      title={templateId ? 'Edit template' : 'Create template'}
      back={{ label: 'Back to templates', href: destination }}
      actions={
        templateId && query.data?.is_active ? (
          <CreateAction label={startDraftLabel} href={draftFromTemplate(appId, templateId)} />
        ) : undefined
      }
      contentWidth={1120}
    >
      <QueryState query={formQuery} loadingVariant="form">
        <form onInput={() => setDirty(true)} onSubmit={(event) => void save(event)}>
          <Grid columns={{ minWidth: 420, max: 2 }} columnGap={8} rowGap={6} align="start">
            <FormLayout>
              <TextInput
                label="Template name"
                isRequired
                value={name}
                onChange={(value) => setName(truncateToBytes(value, 255))}
                description={`${nameBytes}/255 bytes`}
                isDisabled={operation.blocked()}
              />
              <TextInput
                label="Notification title"
                isRequired
                value={title}
                onChange={(value) => setTitle(truncateToBytes(value, 255))}
                description={`${titleBytes}/255 bytes`}
                isDisabled={operation.blocked()}
              />
              <TextArea
                label="Message"
                isRequired
                rows={6}
                value={body}
                onChange={(value) => setBody(truncateToBytes(value, 4096))}
                description={`${bodyBytes}/4096 bytes`}
                isDisabled={operation.blocked()}
              />
              <CheckboxInput
                ref={activeInput}
                label="Active for new campaigns"
                value={active}
                onChange={setActive}
                isDisabled={operation.blocked()}
              />
              {deleteConflict ? (
                <Banner
                  role="alert"
                  status="error"
                  title="This template is used by a campaign"
                  description={
                    query.data?.is_active
                      ? 'To stop using it in new campaigns, clear Active for new campaigns and save. Existing campaign references are kept.'
                      : 'This template is already inactive. Existing campaigns still reference it.'
                  }
                  endContent={
                    query.data?.is_active ? (
                      <Button
                        type="button"
                        label="Review active setting"
                        variant="secondary"
                        onClick={() => activeInput.current?.focus()}
                      />
                    ) : undefined
                  }
                />
              ) : (
                <WriteFeedback
                  operation={operation}
                  errorTitle={writeIntent === 'delete' ? 'Unable to delete template' : undefined}
                />
              )}
              <Stack direction="horizontal" gap={2} wrap="wrap">
                <SubmitAction
                  label={operation.pending() && !deletePending ? 'Saving…' : 'Save template'}

                  isLoading={operation.pending() && !deletePending}
                  isDisabled={operation.blocked()}
                />
                {templateId && (
                  <Button
                    label="Delete template"
                    type="button"
                    variant="destructive"
                    onClick={() => setConfirmingDelete(true)}
                    isDisabled={operation.blocked()}
                  />
                )}
              </Stack>
            </FormLayout>
            <Stack gap={4}>
              <Heading level={2}>Notification preview</Heading>
              <AndroidNotificationPreview
                applicationName={application.data?.name ?? 'Application'}
                title={title}
                body={body}
                context="template"
              />
            </Stack>
          </Grid>
        </form>
      </QueryState>
      <AlertDialog
        isOpen={confirmingDelete}
        onOpenChange={(open) => {
          if (!open && !operation.pending()) setConfirmingDelete(false);
        }}
        title={`Delete template “${query.data?.name ?? ''}”?`}
        description="This permanently deletes the template. If a campaign still uses it, you can make it inactive to prevent future use."
        actionLabel="Delete template"
        isActionLoading={deletePending}
        onAction={() => void remove()}
      />
    </PageFrame>
  );
}
