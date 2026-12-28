import { useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useSearchParams } from 'react-router-dom';
import { limitSearchTerm, useSearchTerm } from '../../components/ui/useSearchTerm';
import { useAuth } from '../../app/auth-context';
import { ApiError, data, errorMessage, request, type WriteConditions } from '../../lib/api/client';
import type { Page } from '../../lib/api/types';
export function useDirectoryFilter() {
  const [params, setParams] = useSearchParams();
  const keyword = limitSearchTerm(params.get('q') ?? '');
  return {
    keyword,
    suffix: keyword.trim() ? `?${new URLSearchParams({ q: keyword })}` : '',
    setKeyword(value: string) {
      const q = limitSearchTerm(value);
      setParams(q ? { q } : {}, { replace: true });
    },
  };
}

export function usePage<T>(path: string, options: { enabled?: boolean; keyword?: string } = {}) {
  const { term, isSettling } = useSearchTerm(options.keyword ?? '');
  const [position, setPosition] = useState({ term, cursors: [] as string[] });
  const cursors = position.term === term ? position.cursors : [];
  const params = new URLSearchParams({ limit: '20' });
  const after = cursors.at(-1);
  if (after) params.set('after_id', after);
  if (term) params.set('q', term);
  const query = useQuery({
    queryKey: ['directory', path, after ?? '', term],
    queryFn: ({ signal }) => data<Page<T>>(`${path}?${params}`, signal),
    enabled: (options.enabled ?? true) && !isSettling,
    placeholderData: (previous, previousQuery) =>
      previousQuery?.queryKey[1] === path && previousQuery.queryKey[3] === term
        ? previous
        : undefined,
  });
  return {
    query,
    isSettling,
    term,
    cursors: () => cursors,
    setCursors(update: (current: string[]) => string[]) {
      setPosition((current) => ({
        term,
        cursors: update(current.term === term ? current.cursors : []),
      }));
    },
  };
}
export function hasPageNavigation<T>(page: ReturnType<typeof usePage<T>>) {
  return (
    !page.isSettling &&
    !page.query.isPending &&
    !page.query.isError &&
    (!!page.query.data?.items.length || page.cursors().length > 0)
  );
}
export function useWrite() {
  const auth = useAuth();
  const [, setPending] = useState(false);
  const [, setError] = useState('');
  const [, setStatus] = useState<number | null>(null);
  const [, setUncertain] = useState(false);
  const inFlight = useRef(false);
  const latestStatus = useRef<number | null>(null);
  const latestError = useRef('');
  const uncertainResult = useRef(false);
  async function write<T>(
    path: string,
    method: string,
    body?: unknown,
    conditions: WriteConditions = {},
  ): Promise<T | undefined> {
    if (inFlight.current || uncertainResult.current) return;
    inFlight.current = true;
    latestError.current = '';
    latestStatus.current = null;
    setPending(true);
    setError('');
    setStatus(null);
    try {
      const result = await request<T>(`/bff/api${path}`, {
        method,
        body,
        csrf: auth.csrf(),
        ...conditions,
      });
      return result ?? ({} as T);
    } catch (cause) {
      latestStatus.current = cause instanceof ApiError ? cause.status : null;
      setStatus(latestStatus.current);
      if (cause instanceof ApiError && cause.status === 401)
        window.dispatchEvent(new Event('hello:session-expired'));
      if (!(cause instanceof ApiError) || cause.status === 0 || cause.status >= 500) {
        uncertainResult.current = true;
        setUncertain(true);
      }
      latestError.current =
        cause instanceof ApiError && cause.status === 503
          ? 'Service unavailable. Check the outcome before trying again.'
          : errorMessage(cause);
      setError(latestError.current);
    } finally {
      inFlight.current = false;
      setPending(false);
    }
  }
  return {
    write,
    pending: () => inFlight.current,
    error: () => latestError.current,
    status: () => latestStatus.current,
    uncertain: () => uncertainResult.current,
    blocked: () => inFlight.current || uncertainResult.current,
  };
}
const dateFormatter = new Intl.DateTimeFormat('en-GB', {
  dateStyle: 'medium',
  timeStyle: 'short',
});
export function date(value?: string | null) {
  if (!value || !Number.isFinite(new Date(value).getTime())) return '—';
  return dateFormatter.format(new Date(value));
}
