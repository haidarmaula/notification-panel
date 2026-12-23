const labels = new Map([
  ['unregistered', 'Device no longer registered'],
  ['ttl_expired', 'Delivery expired'],
  ['retry_budget_exhausted', 'Retry limit reached'],
]);

export function failureReasonLabel(reason: string) {
  return labels.get(reason) ?? reason.replaceAll('_', ' ');
}
