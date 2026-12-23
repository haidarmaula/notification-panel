import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Banner } from '@astryxdesign/core/Banner';
import { Button } from '@astryxdesign/core/Button';
import { Dialog, DialogHeader } from '@astryxdesign/core/Dialog';
import { Link } from '@astryxdesign/core/Link';
import { HStack, VStack } from '@astryxdesign/core/Stack';
import { Text } from '@astryxdesign/core/Text';
import { useAuth } from '../../app/auth-context';
import { Failure, Loading } from '../../components/ui/Feedback';
import { ApiError, data, errorMessage, request } from '../../lib/api/client';

type Preview = { eligible_devices: number; retry_campaign_id?: string; held?: boolean };

export function RetryFailedDevices({
  path,
  failedDevices,
  retryHref,
}: {
  path: string;
  failedDevices: number;
  retryHref: (id: string) => string;
}) {
  const [open, setOpen] = useState(false);
  const auth = useAuth();
  const client = useQueryClient();
  const url = `${path}/retry-failed`;
  const queryKey = ['campaign-retry-preview', path];
  const preview = useQuery({
    queryKey,
    queryFn: ({ signal }) => data<Preview>(url, signal),
    staleTime: 0,
  });
  const submit = useMutation({
    mutationFn: (expectedDevices: number) =>
      request<{ data: { id: string } }>(`/bff/api${url}`, {
        method: 'POST',
        csrf: auth.csrf(),
        body: { expected_devices: expectedDevices },
      }),
    onSuccess: ({ data: accepted }) => {
      client.setQueryData<Preview>(queryKey, {
        eligible_devices: 0,
        retry_campaign_id: accepted.id,
      });
      void client.invalidateQueries({ queryKey: ['campaigns'] });
      void client.invalidateQueries({ queryKey: ['recent-campaigns'] });
    },
    onError: (error) => {
      if (error instanceof ApiError && error.status === 401) {
        window.dispatchEvent(new Event('hello:session-expired'));
      }
      void preview.refetch();
    },
  });
  const retryID = submit.data?.data.id ?? preview.data?.retry_campaign_id;
  const eligible = preview.data?.eligible_devices ?? 0;
  const skipped = Math.max(0, failedDevices - eligible);
  function showDialog(next: boolean) {
    if (submit.isPending) return;
    if (next) submit.reset();
    setOpen(next);
  }

  return (
    <>
      {retryID ? (
        <Button label="View retry results" variant="secondary" href={retryHref(retryID)} />
      ) : (
        <Button
          label="Retry failed devices"
          variant="secondary"
          isDisabled={preview.isPending}
          onClick={() => showDialog(true)}
        />
      )}
      <Dialog
        aria-label="Retry failed devices"
        isOpen={open && (!retryID || submit.isSuccess)}
        onOpenChange={showDialog}
        purpose="form"
        width={480}
      >
        <VStack gap={4}>
          <DialogHeader
            title="Retry failed devices"
            onOpenChange={submit.isPending ? undefined : showDialog}
          />
          {retryID ? (
            <VStack gap={3}>
              <Banner
                status="info"
                role="status"
                title="Retry queued"
                description="Delivery results are recorded in the retry campaign."
              />
              <HStack>
                <Link href={retryHref(retryID)} hasUnderline>
                  View retry results
                </Link>
              </HStack>
            </VStack>
          ) : preview.isPending ? (
            <Loading />
          ) : preview.isError ? (
            <Failure error={preview.error} retry={() => void preview.refetch()} />
          ) : preview.data?.held ? (
            <Banner
              status="warning"
              role="status"
              title="Delivery is on hold"
              description="Retry is unavailable while sending is paused for this application."
            />
          ) : (
            <VStack gap={3}>
              <Text>
                {eligible
                  ? `The original message will be queued in a new campaign for ${eligible.toLocaleString('en-GB')} eligible failed ${eligible === 1 ? 'device' : 'devices'}.`
                  : 'There are currently no failed devices eligible for retry.'}
              </Text>
              {skipped > 0 && (
                <Text color="secondary">
                  {skipped.toLocaleString('en-GB')} of {failedDevices.toLocaleString('en-GB')}{' '}
                  failed devices will be skipped. Retry requires a current installation with a
                  confirmed failure and no recorded receipt.
                </Text>
              )}
              {submit.isError && (
                <Banner
                  status="error"
                  role="alert"
                  title="Retry request needs review"
                  description={errorMessage(submit.error)}
                />
              )}
              <HStack gap={2} hAlign="end" wrap="wrap">
                <Button
                  label="Cancel"
                  variant="secondary"
                  isDisabled={submit.isPending}
                  onClick={() => showDialog(false)}
                />
                <Button
                  label="Queue retry"
                  variant="primary"
                  isLoading={submit.isPending}
                  isDisabled={eligible === 0 || preview.isFetching || submit.isPending}
                  onClick={() => submit.mutate(eligible)}
                />
              </HStack>
            </VStack>
          )}
        </VStack>
      </Dialog>
    </>
  );
}
