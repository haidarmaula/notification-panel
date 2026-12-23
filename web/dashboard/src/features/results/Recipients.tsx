import { useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { ArrowDownTrayIcon, ChevronRightIcon } from '@heroicons/react/24/outline';
import { Banner } from '@astryxdesign/core/Banner';
import { Button } from '@astryxdesign/core/Button';
import { Dialog, DialogHeader } from '@astryxdesign/core/Dialog';
import { EmptyState } from '@astryxdesign/core/EmptyState';
import { Grid } from '@astryxdesign/core/Grid';
import { Icon } from '@astryxdesign/core/Icon';
import { Selector } from '@astryxdesign/core/Selector';
import { HStack, VStack } from '@astryxdesign/core/Stack';
import { proportional, Table, type TableColumn } from '@astryxdesign/core/Table';
import { Text } from '@astryxdesign/core/Text';
import { TextInput } from '@astryxdesign/core/TextInput';
import { Failure, Loading } from '../../components/ui/Feedback';
import { limitSearchTerm, useSearchTerm } from '../../components/ui/useSearchTerm';
import { data } from '../../lib/api/client';
import type { components } from '../../lib/api/generated/staff';
import type { Page } from '../../lib/api/types';
import { csvCell } from '../../lib/csv';
import { downloadFile } from '../../lib/download';
import { FailedDevices } from './FailedDevices';
import { failureReasonLabel } from './failure-reason';

type Recipient = components['schemas']['CampaignRecipient'];
type Filters = { search: string; outcome: string };
type ExportFormat = 'csv' | 'xlsx';

const outcomes = [
  { value: 'all', label: 'All outcomes' },
  { value: 'sent', label: 'Sent to provider' },
  { value: 'received', label: 'Received on device' },
  { value: 'failed', label: 'Has a failed device' },
  { value: 'pending', label: 'Has a pending device' },
];

const deviceColumns = [
  { key: 'sent_devices', label: 'Sent' },
  { key: 'received_devices', label: 'Received' },
  { key: 'failed_devices', label: 'Failed' },
  { key: 'pending_devices', label: 'Pending' },
] as const;

function recipientColumns(showFailures: (recipient: Recipient) => void): TableColumn<Recipient>[] {
  return [
    {
      key: 'external_id',
      header: 'External ID',
      width: proportional(2, { minWidth: 148 }),
      renderCell: (recipient) => <Text weight="semibold">{recipient.external_id || '—'}</Text>,
    },
    ...deviceColumns.map(({ key, label }) => ({
      key,
      header: label,
      width: proportional(1, { minWidth: 96 }),
      renderCell: (recipient: Recipient) => {
        const count = recipient[key].toLocaleString('en-GB');
        if (key !== 'failed_devices') return count;
        if (!recipient.failed_devices) return <Text color="secondary">{count}</Text>;
        return (
          <Button
            label={count}
            aria-label={`View ${count} failed ${recipient.failed_devices === 1 ? 'device' : 'devices'} for External ID ${recipient.external_id || recipient.user_id}`}
            aria-haspopup="dialog"
            variant="secondary"
            size="sm"
            endContent={<Icon icon={ChevronRightIcon} size="sm" />}
            onClick={() => showFailures(recipient)}
          />
        );
      },
    })),
    {
      key: 'failure_reasons',
      header: 'Failure reason',
      width: proportional(2, { minWidth: 180 }),
      renderCell: (recipient) => (
        <Text color="secondary">
          {recipient.failure_reasons.map(failureReasonLabel).join(', ') || '—'}
        </Text>
      ),
    },
  ];
}

function fetchRecipients(
  path: string,
  filters: Filters,
  cursor: string,
  limit: number,
  signal: AbortSignal,
) {
  const params = new URLSearchParams({ limit: String(limit) });
  if (filters.search) params.set('q', filters.search);
  if (filters.outcome !== 'all') params.set('outcome', filters.outcome);
  if (cursor) params.set('after_id', cursor);
  return data<Page<Recipient>>(`${path}/recipients?${params}`, signal);
}

const reportHeader = [
  'External ID',
  ...deviceColumns.map(({ label }) => `${label} devices`),
  'Failure reasons',
];

function reportRow(recipient: Recipient) {
  return [
    recipient.external_id,
    ...deviceColumns.map(({ key }) => recipient[key]),
    recipient.failure_reasons.join(', '),
  ];
}

function recipientReportCsv(values: (string | number)[][]) {
  const rows = values.map(([externalID, ...countsAndReasons]) => {
    // Guard identifiers against spreadsheet conversion while retaining the digits.
    const id = String(externalID);
    return [/^(0\d+|\d{16,})$/.test(id) ? "'" + id : id, ...countsAndReasons]
      .map(csvCell)
      .join(',');
  });
  return new Blob(
    ['\uFEFF', [reportHeader.map(csvCell).join(','), ...rows].join('\r\n') + '\r\n'],
    {
      type: 'text/csv;charset=utf-8',
    },
  );
}

export function Recipients({ path, campaignId }: { path: string; campaignId: string }) {
  const [input, setInput] = useState('');
  const [outcome, setOutcome] = useState('all');
  const [cursors, setCursors] = useState<string[]>([]);
  const [exporting, setExporting] = useState<ExportFormat>();
  const [selected, setSelected] = useState<Recipient>();
  const [feedback, setFeedback] = useState<{ message: string; error?: boolean }>();
  const request = useRef<AbortController | null>(null);
  const { term, isSettling } = useSearchTerm(input);
  const cursor = cursors.at(-1) ?? '';
  const filters = { search: term, outcome };
  const filtered = !!input.trim() || outcome !== 'all';
  const recipients = useQuery({
    queryKey: ['campaign-recipients', path, term, outcome, cursor],
    enabled: !isSettling,
    queryFn: ({ signal }) => fetchRecipients(path, filters, cursor, 20, signal),
  });
  const rows = recipients.data?.items ?? [];

  useEffect(() => () => request.current?.abort(), []);

  function changeFailureDialog(open: boolean) {
    if (!open) setSelected(undefined);
  }

  function clearFilters() {
    setInput('');
    setOutcome('all');
    setCursors([]);
    setFeedback(undefined);
  }

  async function download(format: ExportFormat) {
    if (request.current || isSettling) return;
    const controller = new AbortController();
    request.current = controller;
    setExporting(format);
    setFeedback(undefined);
    try {
      const values: (string | number)[][] = [];
      let after = '';
      do {
        const page = await fetchRecipients(path, filters, after, 100, controller.signal);
        controller.signal.throwIfAborted();
        for (const row of page.items) values.push(reportRow(row));
        const next = page.next_after_id;
        if (next && BigInt(next) <= BigInt(after || '0'))
          throw new Error('Invalid recipient cursor');
        after = next ?? '';
      } while (after);
      if (!values.length) {
        setFeedback({ message: 'No recipients match the current filters.' });
        return;
      }
      const file =
        format === 'xlsx'
          ? await (
              await import('./recipient-report-excel')
            ).recipientReportExcel(reportHeader, values)
          : recipientReportCsv(values);
      controller.signal.throwIfAborted();
      downloadFile(file, `campaign-${campaignId}-recipients.${format}`);
      setFeedback({
        message: `Downloaded ${values.length.toLocaleString('en-GB')} ${values.length === 1 ? 'recipient' : 'recipients'}.`,
      });
    } catch {
      if (!controller.signal.aborted) {
        setFeedback({ error: true, message: 'The report could not be downloaded. Try again.' });
      }
    } finally {
      request.current = null;
      if (!controller.signal.aborted) setExporting(undefined);
    }
  }

  return (
    <VStack gap={4}>
      <Text color="secondary">One row per External ID with a device in this campaign.</Text>
      <HStack gap={3} wrap="wrap" hAlign="between" vAlign="end">
        <VStack width="100%" maxWidth={420}>
          <Grid columns={{ minWidth: 150, max: 2 }} gap={3}>
            <TextInput
              label="Search External ID"
              placeholder="Enter External ID"
              type="search"
              value={input}
              onChange={(value) => {
                setInput(limitSearchTerm(value));
                setCursors([]);
                setFeedback(undefined);
              }}
              width="100%"
              isDisabled={!!exporting}
              hasClear
            />
            <Selector
              label="Device outcome"
              value={outcome}
              options={outcomes}
              onChange={(value) => {
                setOutcome(value);
                setCursors([]);
                setFeedback(undefined);
              }}
              width="100%"
              isDisabled={!!exporting}
            />
          </Grid>
        </VStack>
        <HStack gap={2} wrap="wrap">
          <Button
            label="Download CSV"
            variant="secondary"
            icon={<Icon icon={ArrowDownTrayIcon} size="sm" />}
            isDisabled={isSettling || recipients.isFetching || !rows.length || !!exporting}
            isLoading={exporting === 'csv'}
            onClick={() => void download('csv')}
          />
          <Button
            label="Download Excel"
            variant="secondary"
            icon={<Icon icon={ArrowDownTrayIcon} size="sm" />}
            isDisabled={isSettling || recipients.isFetching || !rows.length || !!exporting}
            isLoading={exporting === 'xlsx'}
            onClick={() => void download('xlsx')}
          />
        </HStack>
      </HStack>
      {feedback?.error ? (
        <Banner role="alert" status="error" title={feedback.message} />
      ) : feedback ? (
        <Text role="status" color="secondary">
          {feedback.message}
        </Text>
      ) : null}
      {isSettling || recipients.isPending ? (
        <Loading />
      ) : recipients.isError ? (
        <Failure error={recipients.error} retry={() => void recipients.refetch()} />
      ) : rows.length === 0 ? (
        <EmptyState
          title={
            cursors.length
              ? 'No recipients on this page'
              : filtered
                ? 'No matching recipients'
                : 'No recipient records yet'
          }
          description={
            cursors.length
              ? 'Go back to see earlier recipients.'
              : filtered
                ? 'Try a different External ID or outcome.'
                : 'Recipients appear when delivery is prepared for their devices.'
          }
          actions={
            filtered ? (
              <Button label="Clear filters" variant="secondary" onClick={clearFilters} />
            ) : undefined
          }
          isCompact
        />
      ) : (
        <Table
          aria-label="Recipient delivery report"
          density="balanced"
          hasHover
          data={rows}
          columns={recipientColumns(setSelected)}
          idKey="user_id"
        />
      )}
      {!isSettling &&
        !recipients.isPending &&
        !recipients.isError &&
        (cursors.length > 0 || !!recipients.data.next_after_id) && (
          <HStack gap={3} wrap="wrap" hAlign="between" vAlign="center">
            <Text>Page {cursors.length + 1}</Text>
            <HStack gap={2}>
              <Button
                label="Previous"
                variant="secondary"
                size="sm"
                isDisabled={!cursors.length || recipients.isFetching}
                onClick={() => setCursors((current) => current.slice(0, -1))}
              />
              <Button
                label="Next"
                variant="secondary"
                size="sm"
                isDisabled={!recipients.data.next_after_id || recipients.isFetching}
                onClick={() => {
                  const next = recipients.data.next_after_id;
                  if (next) setCursors((current) => [...current, next]);
                }}
              />
            </HStack>
          </HStack>
        )}
      <Dialog
        aria-label="Failed devices"
        isOpen={!!selected}
        onOpenChange={changeFailureDialog}
        width={480}
      >
        {selected && (
          <VStack gap={4}>
            <DialogHeader
              title="Failed devices"
              subtitle={
                <Text as="span" wordBreak="break-word" color="secondary">
                  External ID {selected.external_id || 'unavailable'}
                </Text>
              }
              onOpenChange={changeFailureDialog}
            />
            <FailedDevices key={selected.user_id} path={path} userId={selected.user_id} />
          </VStack>
        )}
      </Dialog>
    </VStack>
  );
}
