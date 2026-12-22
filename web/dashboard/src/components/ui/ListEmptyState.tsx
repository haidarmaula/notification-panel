import type { ComponentProps, ReactNode } from 'react';
import { Button } from '@astryxdesign/core/Button';
import { EmptyState } from '@astryxdesign/core/EmptyState';
import { Icon } from '@astryxdesign/core/Icon';

type EmptyMessage = {
  title: string;
  description: string;
};

export function ListEmptyState({
  icon,
  title,
  description,
  action,
  filtered,
  onFirstPage,
}: EmptyMessage & {
  icon: ComponentProps<typeof Icon>['icon'];
  action?: ReactNode;
  filtered?: EmptyMessage & { onClear: () => void };
  onFirstPage?: () => void;
}) {
  const message = onFirstPage
    ? { title: 'No records on this page', description: 'Return to the first page to see the list.' }
    : (filtered ?? { title, description });
  const nextAction = onFirstPage ? (
    <Button label="Back to first page" variant="secondary" onClick={onFirstPage} />
  ) : filtered ? (
    <Button label="Clear filters" variant="secondary" onClick={filtered.onClear} />
  ) : (
    action
  );

  return (
    <EmptyState
      headingLevel={2}
      icon={<Icon icon={icon} size="md" />}
      title={message.title}
      description={message.description}
      actions={nextAction}
    />
  );
}
