export function describeAudience(targets: readonly { type: string }[]) {
  if (targets.some((target) => target.type === 'BROADCAST')) return 'All recipients';
  if (targets.length === 0) return 'No recipients selected';

  return (
    [
      ['INDIVIDUAL', 'user'],
      ['SEGMENT', 'segment'],
      ['UPLOAD', 'upload'],
    ]
      .flatMap(([type, label]) => {
        const count = targets.filter((target) => target.type === type).length;
        return count ? [`${count} ${label}${count === 1 ? '' : 's'}`] : [];
      })
      .join(', ') || 'Selected recipients'
  );
}
