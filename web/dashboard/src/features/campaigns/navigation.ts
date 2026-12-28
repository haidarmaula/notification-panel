export function campaignNavigation(
  appId: string,
  search: URLSearchParams,
  fromLogs = search.get('from') === 'logs',
) {
  const list = new URLSearchParams();
  for (const key of fromLogs ? ['q', 'status', 'pages', 'archive'] : ['q', 'status', 'pages']) {
    const value = search.get(key);
    if (value) list.set(key, value);
  }
  const query = list.toString();
  const listPath = `/apps/${appId}/${fromLogs ? 'logs' : 'campaigns'}`;
  const back = {
    label: fromLogs ? 'Back to delivery logs' : 'Back to campaigns',
    href: query ? `${listPath}?${query}` : listPath,
  };

  if (fromLogs) list.set('from', 'logs');
  return {
    fromLogs,
    back,
    withContext(path: string) {
      return list.size ? `${path}?${list}` : path;
    },
  };
}
