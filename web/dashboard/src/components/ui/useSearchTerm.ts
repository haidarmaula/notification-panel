import { useEffect, useState } from 'react';

export function limitSearchTerm(input: string) {
  return Array.from(input).slice(0, 120).join('');
}

export function useSearchTerm(input: string) {
  const term = input.trim();
  const [settled, setSettled] = useState(term);
  useEffect(() => {
    const timer = window.setTimeout(() => setSettled(term), 250);
    return () => window.clearTimeout(timer);
  }, [term]);
  return { term: settled, isSettling: term !== settled };
}
