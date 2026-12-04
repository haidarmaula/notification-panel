import { isLocalTestDevicesPath, localTestDevicesPath } from './local-test-devices';

export function signInDestination(value: unknown) {
  if (typeof value !== 'string' || !value.startsWith('/apps') || value.includes('\\')) {
    return '/apps';
  }
  const destination = new URL(value, window.location.origin);
  const { pathname, search, hash } = destination;
  if (pathname !== '/apps' && !pathname.startsWith('/apps/')) return '/apps';
  if (pathname === localTestDevicesPath && !isLocalTestDevicesPath(pathname)) return '/apps';
  return `${pathname}${search}${hash}`;
}
