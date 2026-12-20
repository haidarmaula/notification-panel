import { BackAction, SubmitAction } from '../../components/ui/Actions';
import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { XMarkIcon } from '@heroicons/react/24/outline';
import { Button } from '@astryxdesign/core/Button';
import { Card } from '@astryxdesign/core/Card';
import { CheckboxInput } from '@astryxdesign/core/CheckboxInput';
import { Collapsible } from '@astryxdesign/core/Collapsible';
import { FormLayout } from '@astryxdesign/core/FormLayout';
import { Grid } from '@astryxdesign/core/Grid';
import { Heading } from '@astryxdesign/core/Heading';
import { Icon } from '@astryxdesign/core/Icon';
import { Link } from '@astryxdesign/core/Link';
import { Layout, LayoutContent, LayoutFooter, LayoutHeader } from '@astryxdesign/core/Layout';
import { Section } from '@astryxdesign/core/Section';
import { HStack, VStack } from '@astryxdesign/core/Stack';
import { Text } from '@astryxdesign/core/Text';
import { TextArea } from '@astryxdesign/core/TextArea';
import { TextInput } from '@astryxdesign/core/TextInput';
import { useUnsaved } from '../../app/unsaved';
import { useAuth } from '../../app/auth-context';
import { ApiError, data, errorMessage, request } from '../../lib/api/client';
import { usePageFocus } from '../../components/ui/usePageFocus';
import { limitSearchTerm, useSearchTerm } from '../../components/ui/useSearchTerm';
import { Failure, Loading, RecipientLabel } from '../../components/ui/Feedback';
import type { Application, Campaign, Page } from '../../lib/api/types';
import { campaignNavigation } from './navigation';
import { describeAudience } from './audience';
import {
  bodyCharacterLimit,
  countCharacters,
  draftSchema,
  titleCharacterLimit,
} from './validation';
import { AndroidNotificationPreview } from './AndroidNotificationPreview';
import { CampaignImageField } from './CampaignImageField';

type Target = { type: 'BROADCAST' } | { type: 'SEGMENT' | 'INDIVIDUAL'; id: string };
type DirectoryItem = {
  id: string;
  name?: string | null;
  external_id?: string;
  description?: string | null;
};

export default function Editor() {
  usePageFocus();
  const { appId = '', campaignId } = useParams();
  const [search] = useSearchParams();
  const navigation = campaignNavigation(appId, search);
  const auth = useAuth();
  const navigate = useNavigate();
  const client = useQueryClient();
  const setDirty = useUnsaved();
  const editing = Boolean(campaignId);
  const selectedTemplate =
    !campaignId && /^[1-9][0-9]{0,18}$/.test(search.get('template') ?? '')
      ? search.get('template')
      : null;
  const [title, setTitle] = useState('');
  const [body, setBody] = useState('');
  const [image, setImage] = useState<string>();
  const [imagePending, setImagePending] = useState(false);
  const [targets, setTargets] = useState<Target[]>([]);
  const [individualTargets, setIndividualTargets] = useState<Target[]>([]);
  const [targetNames, setTargetNames] = useState<Record<string, string>>({});
  const [kind, setKind] = useState<'INDIVIDUAL' | 'SEGMENT'>('INDIVIDUAL');
  const [cursors, setCursors] = useState<string[]>([]);
  const [recipientSearch, setRecipientSearch] = useState('');
  const { term, isSettling } = useSearchTerm(recipientSearch);
  const [loaded, setLoaded] = useState('');
  const [templateLoaded, setTemplateLoaded] = useState(false);
  const [fieldErrors, setFieldErrors] = useState<
    Partial<Record<'title' | 'body' | 'targets', string>>
  >({});
  const [previewOpen, setPreviewOpen] = useState(
    () => window.matchMedia('(min-width: 761px)').matches,
  );
  const [error, setError] = useState('');
  const [uncertain, setUncertain] = useState(false);
  const [copyState, setCopyState] = useState<'copied' | 'manual' | null>(null);
  const copyRef = useRef<HTMLButtonElement>(null);
  const titleRef = useRef<HTMLInputElement>(null);
  const bodyRef = useRef<HTMLTextAreaElement>(null);
  const targetsRef = useRef<HTMLInputElement>(null);
  const alive = useRef(true);
  const currentIdentity = useRef({ appId, campaignId });
  useEffect(() => {
    currentIdentity.current = { appId, campaignId };
  }, [appId, campaignId]);
  const template = useQuery({
    queryKey: ['template', appId, selectedTemplate],
    queryFn: ({ signal }) =>
      data<{
        id: string;
        name: string;
        title_template: string;
        body_template: string;
        is_active: boolean;
      }>(`/apps/${appId}/templates/${selectedTemplate}`, signal),
    enabled: Boolean(selectedTemplate),
  });
  const application = useQuery({
    queryKey: ['application', appId],
    queryFn: ({ signal }) => data<Application>(`/apps/${appId}`, signal),
    enabled: Boolean(appId),
  });
  const draft = useQuery({
    queryKey: ['campaign', appId, campaignId],
    queryFn: ({ signal }) => data<Campaign>(`/apps/${appId}/campaigns/${campaignId}`, signal),
    enabled: editing,
  });
  const isBroadcast = targets.some((target) => target.type === 'BROADCAST');
  const cursor = cursors.at(-1) ?? '';
  const audienceParams = new URLSearchParams({ limit: '20' });
  if (cursor) audienceParams.set('after_id', cursor);
  if (term) audienceParams.set('q', term);
  const choices = useQuery({
    queryKey: ['audience', appId, kind, cursor, term],
    enabled: Boolean(appId) && !isBroadcast && !isSettling,
    queryFn: ({ signal }) =>
      data<Page<DirectoryItem>>(
        `/apps/${appId}/${kind === 'INDIVIDUAL' ? 'users' : 'segments'}?${audienceParams}`,
        signal,
      ),
  });
  const templateData = template.isSuccess ? template.data : undefined;
  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);
  useEffect(() => {
    const media = window.matchMedia('(min-width: 761px)');
    const update = () => setPreviewOpen(media.matches);
    media.addEventListener('change', update);
    return () => media.removeEventListener('change', update);
  }, []);
  useEffect(() => {
    if (templateData?.is_active && !templateLoaded) {
      setTemplateLoaded(true);
      setTitle(templateData.title_template);
      setBody(templateData.body_template);
      setDirty(true);
    }
  }, [templateData, templateLoaded, setDirty]);
  useEffect(() => {
    const campaign = draft.data;
    const identity = `${appId}:${campaignId}`;
    if (campaign && loaded !== identity) {
      setTitle(campaign.title);
      setBody(campaign.body);
      setImage(undefined);
      setTargets(
        campaign.targets.flatMap<Target>((target) =>
          target.type === 'BROADCAST'
            ? [{ type: 'BROADCAST' }]
            : (target.type === 'INDIVIDUAL' || target.type === 'SEGMENT') && target.id
              ? [{ type: target.type, id: target.id }]
              : [],
        ),
      );
      setLoaded(identity);
    }
  }, [draft.data, loaded, appId, campaignId]);

  const mutation = useMutation({
    mutationFn: async (payload: {
      title: string;
      body: string;
      targets: Target[];
      template_id: string | null;
      image?: string;
    }) =>
      request<{ data: { id: string } }>(
        `/bff/api/apps/${appId}/campaigns${campaignId ? `/${campaignId}` : ''}`,
        {
          method: editing ? 'PUT' : 'POST',
          csrf: auth.csrf(),
          body: payload,
        },
      ),
  });
  const templateDisabled = Boolean(
    selectedTemplate && (!templateLoaded || !templateData?.is_active),
  );
  const editable =
    !editing ||
    (draft.data?.status === 'DRAFT' &&
      !draft.data.targets.some((target) => target.type === 'UPLOAD'));
  const showRecovery =
    Boolean(title || body) &&
    (uncertain || (editing && loaded === `${appId}:${campaignId}` && (!editable || draft.isError)));
  const messageText = [title, body].filter(Boolean).join('\n\n');
  useEffect(() => {
    if (showRecovery && document.activeElement === document.body) copyRef.current?.focus();
  }, [showRecovery]);

  async function copyMessage() {
    try {
      await navigator.clipboard.writeText(messageText);
      setCopyState('copied');
    } catch {
      setCopyState('manual');
    }
  }

  const titleCount = useMemo(() => countCharacters(title), [title]);
  const bodyCount = useMemo(() => countCharacters(body), [body]);
  const titleError =
    titleCount > titleCharacterLimit
      ? `Title must be at most ${titleCharacterLimit} characters.`
      : fieldErrors.title;
  const bodyError =
    bodyCount > bodyCharacterLimit
      ? `Message must be at most ${bodyCharacterLimit} characters.`
      : fieldErrors.body;

  function add(item: DirectoryItem) {
    const selected: Target = { type: kind, id: item.id };
    if (
      !targets.some(
        (target) => target.type === selected.type && 'id' in target && target.id === item.id,
      )
    ) {
      setTargets((current) => [
        ...current.filter((target) => target.type !== 'BROADCAST'),
        selected,
      ]);
      setTargetNames((current) => ({
        ...current,
        [`${kind}:${item.id}`]: [item.name, item.external_id].filter(Boolean).join(' · '),
      }));
      setFieldErrors((current) => ({ ...current, targets: undefined }));
      setDirty(true);
    }
  }

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (imagePending) return;
    if (mutation.isPending || uncertain) return;
    setError('');
    setFieldErrors({});
    const parsed = draftSchema.safeParse({ title, body, targets });
    if (!parsed.success) {
      const errors = parsed.error.flatten().fieldErrors;
      setFieldErrors({
        title: errors.title?.[0],
        body: errors.body?.[0],
        targets: errors.targets?.[0],
      });
      const invalid = errors.title
        ? titleRef.current
        : errors.body
          ? bodyRef.current
          : targetsRef.current;
      invalid?.focus();
      invalid?.scrollIntoView({ block: 'center' });
      return;
    }
    const currentAppId = appId;
    const currentCampaignId = campaignId;
    try {
      const result = await mutation.mutateAsync({
        ...parsed.data,
        image,
        template_id: draft.data?.template_id ?? (templateLoaded ? selectedTemplate : null),
      });
      if (
        alive.current &&
        currentIdentity.current.appId === currentAppId &&
        currentIdentity.current.campaignId === currentCampaignId
      )
        setDirty(false);
      await client.invalidateQueries({ queryKey: ['campaigns', currentAppId] });
      await client.invalidateQueries({ queryKey: ['campaign', currentAppId, result.data.id] });
      if (
        alive.current &&
        currentIdentity.current.appId === currentAppId &&
        currentIdentity.current.campaignId === currentCampaignId
      )
        navigate(navigation.withContext(`/apps/${currentAppId}/campaigns/${result.data.id}`));
    } catch (cause) {
      if (cause instanceof ApiError && cause.status === 401)
        window.dispatchEvent(new Event('hello:session-expired'));
      if (cause instanceof ApiError && (cause.status === 0 || cause.status >= 500)) {
        setUncertain(true);
      } else if (editing && cause instanceof ApiError && cause.status === 409) {
        void draft.refetch();
      }
      setError(errorMessage(cause));
    }
  }

  return (
    <Layout
      height="fill"
      padding={6}
      header={
        <LayoutHeader role="region" label="Page header">
          <VStack gap={4}>
            <HStack>
              <BackAction {...navigation.back} />
            </HStack>
            <VStack gap={1}>
              <Heading level={1}>{editing ? 'Edit draft' : 'Create campaign'}</Heading>
              <Text color="secondary">Review your audience and message, then save the draft.</Text>
            </VStack>
          </VStack>
        </LayoutHeader>
      }
      footer={
        editable && !(editing && draft.isPending) ? (
          <LayoutFooter hasDivider>
            <HStack gap={3} wrap="wrap" hAlign="between" vAlign="center">
              <Text role="status" type="supporting">
                Audience: {describeAudience(targets)}
              </Text>
              <SubmitAction
                label={mutation.isPending ? 'Saving…' : 'Save draft'}
                isLoading={mutation.isPending}
                form="campaign-form"
                isDisabled={imagePending || mutation.isPending || uncertain || templateDisabled}
              />
            </HStack>
          </LayoutFooter>
        ) : undefined
      }
    >
      <LayoutContent>
        <VStack gap={6} width="100%" maxWidth={1120}>
          {selectedTemplate && template.isError && (
            <Failure error={template.error} retry={() => void template.refetch()} />
          )}
          {selectedTemplate && templateData && !templateData.is_active && (
            <Text role="alert">This template is inactive. Choose an active template.</Text>
          )}
          {selectedTemplate && templateData?.is_active && (
            <Text>
              From template: {templateData.name}. Review and adjust the message before saving.
            </Text>
          )}
          {showRecovery && (
            <Card>
              <VStack gap={3}>
                <Heading level={2}>Keep your message</Heading>
                <Text role="alert">
                  {uncertain
                    ? 'The save result is uncertain. Check what was saved before trying again.'
                    : draft.isError
                      ? 'The latest draft could not be loaded. You can still copy the title and message you had open.'
                      : 'This draft is no longer editable. You can still copy the title and message you had open.'}
                </Text>
                <HStack gap={3} wrap="wrap" vAlign="center">
                  <Button
                    ref={copyRef}
                    label="Copy title and message"
                    variant="secondary"
                    onClick={() => void copyMessage()}
                  />
                  {editing && !draft.isError ? (
                    <Link href={navigation.withContext(`/apps/${appId}/campaigns/${campaignId}`)}>
                      Open current campaign
                    </Link>
                  ) : (
                    <Link href={navigation.back.href}>Check campaign list</Link>
                  )}
                </HStack>
                {copyState === 'copied' && <Text role="status">Title and message copied.</Text>}
                {copyState === 'manual' && (
                  <>
                    <Text role="status">Select and copy the text below.</Text>
                    <TextArea label="Draft text" value={messageText} isReadOnly rows={5} />
                  </>
                )}
              </VStack>
            </Card>
          )}
          {editing && draft.isPending ? (
            <Loading variant="form" />
          ) : editing && draft.isError ? (
            <Failure error={draft.error} retry={() => void draft.refetch()} />
          ) : !editable ? (
            showRecovery ? null : (
              <Text>Only drafts with supported targets can be edited.</Text>
            )
          ) : (
            <form id="campaign-form" noValidate onSubmit={(event) => void save(event)}>
              <Grid columns={{ minWidth: 420, max: 2 }} columnGap={8} rowGap={6} align="start">
                <VStack gap={6}>
                  <Section padding={6}>
                    <VStack gap={4}>
                      <Heading level={2}>Message</Heading>
                      {!editing && (
                        <Link href={`/apps/${appId}/templates`} isStandalone>
                          {selectedTemplate ? 'Choose another template' : 'Browse templates'}
                        </Link>
                      )}
                      <Text color="secondary">
                        Aim for a title of about 25 characters and put the key point in the first
                        30–35 characters of the message.
                      </Text>
                      <FormLayout>
                        <TextInput
                          ref={titleRef}
                          label="Notification title"
                          value={title}
                          onChange={(value) => {
                            setTitle(value);
                            setFieldErrors((current) => ({ ...current, title: undefined }));
                            setDirty(true);
                          }}
                          description={`${titleCount} / ${titleCharacterLimit} characters${titleError ? ` ${titleError}` : ''}`}
                          status={titleError ? { type: 'error', message: titleError } : undefined}
                          statusVariant="tooltip"
                          placeholder="What would you like to say?"
                          isRequired
                          isDisabled={mutation.isPending || uncertain || templateDisabled}
                        />
                        <TextArea
                          ref={bodyRef}
                          label="Message"
                          value={body}
                          onChange={(value) => {
                            setBody(value);
                            setFieldErrors((current) => ({ ...current, body: undefined }));
                            setDirty(true);
                          }}
                          description={`${bodyCount} / ${bodyCharacterLimit} characters${bodyError ? ` ${bodyError}` : ''}`}
                          status={bodyError ? { type: 'error', message: bodyError } : undefined}
                          statusVariant="tooltip"
                          rows={5}
                          placeholder="Write a message for your recipients…"
                          isRequired
                          isDisabled={mutation.isPending || uncertain || templateDisabled}
                        />
                        {application.data?.campaign_images_enabled && (
                          <CampaignImageField
                            image={image ?? draft.data?.image}
                            onChange={(value) => {
                              setImage(value);
                              if (value) setPreviewOpen(true);
                              setDirty(true);
                            }}
                            onPending={setImagePending}
                            disabled={mutation.isPending || uncertain || templateDisabled}
                          />
                        )}
                      </FormLayout>
                    </VStack>
                  </Section>
                  <Section padding={6}>
                    <VStack gap={4}>
                      <Heading level={2}>Recipients</Heading>
                      <CheckboxInput
                        label="All recipients in this application"
                        description="Leave unchecked to choose specific users or segments."
                        value={isBroadcast}
                        onChange={(checked) => {
                          if (checked) {
                            setIndividualTargets(targets);
                            setTargets([{ type: 'BROADCAST' }]);
                          } else setTargets(individualTargets);
                          setFieldErrors((current) => ({ ...current, targets: undefined }));
                          setDirty(true);
                        }}
                        isDisabled={mutation.isPending || uncertain || templateDisabled}
                      />
                      {!isBroadcast && (
                        <>
                          {targets.length > 0 && (
                            <Collapsible
                              trigger={`Selected recipients (${targets.length})`}
                              defaultIsOpen={false}
                            >
                              <VStack gap={2} role="group" aria-label="Selected recipients">
                                {targets.map((target, index) => (
                                  <HStack
                                    key={`${target.type}:${'id' in target ? target.id : index}`}
                                    gap={2}
                                    wrap="wrap"
                                    hAlign="between"
                                    vAlign="center"
                                  >
                                    <RecipientLabel
                                      appId={appId}
                                      target={target}
                                      name={
                                        'id' in target
                                          ? targetNames[`${target.type}:${target.id}`]
                                          : undefined
                                      }
                                    />
                                    <Button
                                      label={`Remove target ${'id' in target ? target.id : ''}`}
                                      variant="ghost"
                                      size="sm"
                                      icon={<Icon icon={XMarkIcon} size="sm" />}
                                      isDisabled={
                                        mutation.isPending || uncertain || templateDisabled
                                      }
                                      onClick={() => {
                                        setTargets((current) =>
                                          current.filter((_, itemIndex) => itemIndex !== index),
                                        );
                                        setDirty(true);
                                      }}
                                    >
                                      Remove
                                    </Button>
                                  </HStack>
                                ))}
                              </VStack>
                            </Collapsible>
                          )}
                          <HStack gap={2}>
                            <Button
                              label="Users"
                              aria-pressed={kind === 'INDIVIDUAL'}
                              variant={kind === 'INDIVIDUAL' ? 'primary' : 'secondary'}
                              onClick={() => {
                                setKind('INDIVIDUAL');
                                setCursors([]);
                                setRecipientSearch('');
                              }}
                            />
                            <Button
                              label="Segments"
                              aria-pressed={kind === 'SEGMENT'}
                              variant={kind === 'SEGMENT' ? 'primary' : 'secondary'}
                              onClick={() => {
                                setKind('SEGMENT');
                                setCursors([]);
                                setRecipientSearch('');
                              }}
                            />
                          </HStack>
                          <TextInput
                            label={kind === 'INDIVIDUAL' ? 'Search users' : 'Search segments'}
                            type="search"
                            ref={targetsRef}
                            status={
                              fieldErrors.targets
                                ? { type: 'error', message: fieldErrors.targets }
                                : undefined
                            }
                            value={recipientSearch}
                            onChange={(value) => {
                              setRecipientSearch(limitSearchTerm(value));
                              setCursors([]);
                            }}
                            placeholder={
                              kind === 'INDIVIDUAL'
                                ? 'Name, external ID, or user ID'
                                : 'Name or segment ID'
                            }
                            hasClear
                            onKeyDown={(event) => {
                              if (event.key === 'Enter' && !event.nativeEvent.isComposing)
                                event.preventDefault();
                            }}
                          />
                          {isSettling || choices.isPending ? (
                            <Loading label="Loading recipients…" />
                          ) : choices.isError ? (
                            <Failure error={choices.error} retry={() => void choices.refetch()} />
                          ) : (
                            <VStack gap={2}>
                              {choices.data?.items.map((item) => {
                                const name = item.name || item.external_id;
                                const selected = targets.some(
                                  (target) =>
                                    target.type === kind && 'id' in target && target.id === item.id,
                                );
                                return (
                                  <HStack
                                    key={item.id}
                                    gap={3}
                                    wrap="wrap"
                                    hAlign="between"
                                    vAlign="center"
                                  >
                                    <Text>
                                      {name && `${name} `}
                                      {item.name && item.external_id && (
                                        <Text color="secondary">{item.external_id} · </Text>
                                      )}
                                      <Text color="secondary">#{item.id}</Text>
                                    </Text>
                                    <Button
                                      label={`Add ${name ? `${name} ` : ''}#${item.id}`}
                                      type="button"
                                      variant="secondary"
                                      size="sm"
                                      isDisabled={
                                        mutation.isPending ||
                                        uncertain ||
                                        templateDisabled ||
                                        targets.length >= 100 ||
                                        selected
                                      }
                                      onClick={() => add(item)}
                                    >
                                      {selected ? 'Added' : 'Add'}
                                    </Button>
                                  </HStack>
                                );
                              })}
                              {!choices.data?.items.length && (
                                <Text color="secondary">
                                  {term
                                    ? 'No matches. Try a different name or ID.'
                                    : 'No recipients on this page.'}
                                </Text>
                              )}
                              {(cursors.length > 0 || choices.data?.next_after_id) && (
                                <HStack gap={2}>
                                  <Button
                                    label="Previous page"
                                    variant="secondary"
                                    size="sm"
                                    isDisabled={!cursor}
                                    onClick={() => setCursors(cursors.slice(0, -1))}
                                  />
                                  <Button
                                    label="Next page"
                                    variant="secondary"
                                    size="sm"
                                    isDisabled={!choices.data?.next_after_id}
                                    onClick={() => {
                                      const next = choices.data?.next_after_id;
                                      if (next) setCursors([...cursors, next]);
                                    }}
                                  />
                                </HStack>
                              )}
                            </VStack>
                          )}
                        </>
                      )}
                    </VStack>
                  </Section>
                  {error && !showRecovery && <Text role="alert">{error}</Text>}
                </VStack>
                <Section padding={6}>
                  <Collapsible
                    trigger="Notification preview"
                    isOpen={previewOpen}
                    onOpenChange={setPreviewOpen}
                  >
                    <AndroidNotificationPreview
                      applicationName={application.data?.name ?? 'Application'}
                      title={title}
                      body={body}
                      image={image ?? draft.data?.image}
                    />
                  </Collapsible>
                </Section>
              </Grid>
            </form>
          )}
        </VStack>
      </LayoutContent>
    </Layout>
  );
}
