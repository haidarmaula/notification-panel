import { useEffect, useRef, useState, type FormEvent } from 'react';
import { ArrowDownTrayIcon } from '@heroicons/react/24/outline';
import { Button } from '@astryxdesign/core/Button';
import { DateInput, type DateInputProps } from '@astryxdesign/core/DateInput';
import { Dialog, DialogHeader } from '@astryxdesign/core/Dialog';
import { FormLayout } from '@astryxdesign/core/FormLayout';
import { Icon } from '@astryxdesign/core/Icon';
import { Selector } from '@astryxdesign/core/Selector';
import { HStack, VStack } from '@astryxdesign/core/Stack';
import { Text } from '@astryxdesign/core/Text';
import { ApiError, data, errorMessage } from '../../lib/api/client';
import type { CampaignReportRow } from '../../lib/api/types';
import { campaignReportCsv } from './campaign-report-csv';

type DateValue = DateInputProps['value'];
const dayMs = 86_400_000;
const formats = [
  { value: 'csv', label: 'CSV (.csv)' },
  { value: 'xlsx', label: 'Excel (.xlsx)' },
];

function defaultDates() {
  const nowWib = Date.now() + 7 * 60 * 60 * 1000;
  const dateAt = (daysAgo: number) =>
    new Date(nowWib - daysAgo * dayMs).toISOString().slice(0, 10) as NonNullable<DateValue>;
  return { start: dateAt(29), end: dateAt(0) };
}

function downloadReport(file: Blob, name: string) {
  const url = URL.createObjectURL(file);
  const link = document.createElement('a');
  link.href = url;
  link.download = name;
  document.body.append(link);
  try {
    link.click();
  } finally {
    link.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
}

export function CampaignReport({ appId }: { appId: string }) {
  const [initialDates] = useState(defaultDates);
  const [start, setStart] = useState<DateValue>(initialDates.start);
  const [end, setEnd] = useState<DateValue>(initialDates.end);
  const [format, setFormat] = useState<'csv' | 'xlsx'>('csv');
  const [open, setOpen] = useState(false);
  const [pending, setPending] = useState(false);
  const [feedback, setFeedback] = useState<{ message: string; error?: boolean }>();
  const request = useRef<AbortController | null>(null);
  const rangeError =
    start && end && (end < start || Date.parse(end) - Date.parse(start) >= 366 * dayMs)
      ? 'Choose an end date on or after the start date, within 366 days.'
      : '';

  useEffect(() => () => request.current?.abort(), []);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!start || !end || rangeError || request.current) return;
    const controller = new AbortController();
    request.current = controller;
    setFeedback(undefined);
    setPending(true);
    try {
      const params = new URLSearchParams({ start_date: start, end_date: end });
      const rows = await data<CampaignReportRow[]>(
        `/apps/${appId}/campaigns/report?${params}`,
        controller.signal,
      );
      if (controller.signal.aborted) return;
      if (!rows.length) {
        setFeedback({ message: 'No campaigns were queued in this range. Try different dates.' });
        return;
      }
      const file =
        format === 'xlsx'
          ? await (await import('./campaign-report-excel')).campaignReportExcel(rows)
          : new Blob([campaignReportCsv(rows)], { type: 'text/csv;charset=utf-8' });
      if (controller.signal.aborted) return;
      downloadReport(file, `campaign-report-${start}-to-${end}.${format}`);
      setFeedback({
        message:
          rows.length === 1 ? 'Downloaded 1 campaign.' : `Downloaded ${rows.length} campaigns.`,
      });
    } catch (error) {
      if (controller.signal.aborted) return;
      setFeedback({
        error: true,
        message:
          error instanceof ApiError && (error.status === 0 || error.status >= 500)
            ? 'The report could not be downloaded. Try again in a moment.'
            : errorMessage(error),
      });
    } finally {
      request.current = null;
      if (!controller.signal.aborted) setPending(false);
    }
  }

  return (
    <>
      <Button
        label="Export report"
        variant="secondary"
        icon={<Icon icon={ArrowDownTrayIcon} size="sm" />}
        onClick={() => {
          setFeedback(undefined);
          setOpen(true);
        }}
      />
      <Dialog isOpen={open} onOpenChange={(next) => !pending && setOpen(next)} purpose="form">
        <form onSubmit={(event) => void submit(event)}>
          <VStack gap={4}>
            <DialogHeader title="Export campaign report" />
            <Text color="secondary">
              Choose when campaigns were queued for sending. Both dates are included, in Jakarta
              time (WIB).
            </Text>
            <FormLayout>
              <DateInput
                label="Start date"
                presentation="native"
                value={start}
                isRequired
                isDisabled={pending}
                onChange={(value) => {
                  setStart(value);
                  setFeedback(undefined);
                }}
              />
              <DateInput
                label="End date"
                presentation="native"
                value={end}
                isRequired
                isDisabled={pending}
                status={rangeError ? { type: 'error', message: rangeError } : undefined}
                onChange={(value) => {
                  setEnd(value);
                  setFeedback(undefined);
                }}
              />
              <Selector
                label="File format"
                options={formats}
                value={format}
                width="100%"
                isDisabled={pending}
                onChange={(value) => {
                  setFormat(value === 'xlsx' ? 'xlsx' : 'csv');
                  setFeedback(undefined);
                }}
              />
            </FormLayout>
            <Text color="secondary">
              Received and opened count unique users with device receipts. Open rate is opened ÷
              received. Blank cells indicate unavailable figures.
            </Text>
            {feedback && <Text role={feedback.error ? 'alert' : 'status'}>{feedback.message}</Text>}
            <HStack gap={2} wrap="wrap" hAlign="end">
              <Button
                label="Close"
                type="button"
                variant="secondary"
                isDisabled={pending}
                onClick={() => setOpen(false)}
              />
              <Button
                type="submit"
                label={
                  pending
                    ? 'Preparing report…'
                    : format === 'xlsx'
                      ? 'Download Excel'
                      : 'Download CSV'
                }
                variant="primary"
                isLoading={pending}
                isDisabled={pending || !start || !end || !!rangeError}
              />
            </HStack>
          </VStack>
        </form>
      </Dialog>
    </>
  );
}
