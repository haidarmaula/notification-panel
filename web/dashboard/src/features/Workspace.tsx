import { Suspense, useState } from 'react';
import { Navigate, Outlet, useLocation, useParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { useMediaQuery } from '@astryxdesign/core/hooks';
import { AppShell } from '@astryxdesign/core/AppShell';
import { TopNav, TopNavHeading } from '@astryxdesign/core/TopNav';
import {
  SideNav,
  SideNavCollapseButton,
  SideNavHeading,
  SideNavItem,
  SideNavSection,
} from '@astryxdesign/core/SideNav';
import { VStack, HStack, StackItem } from '@astryxdesign/core/Stack';
import { Text } from '@astryxdesign/core/Text';
import { Button } from '@astryxdesign/core/Button';
import { IconButton } from '@astryxdesign/core/IconButton';
import { Icon } from '@astryxdesign/core/Icon';
import { Avatar } from '@astryxdesign/core/Avatar';
import { EmptyState } from '@astryxdesign/core/EmptyState';
import { ListEmptyState } from '../components/ui/ListEmptyState';
import { Banner } from '@astryxdesign/core/Banner';
import { Tooltip } from '@astryxdesign/core/Tooltip';
import { Divider } from '@astryxdesign/core/Divider';
import { DropdownMenu } from '@astryxdesign/core/DropdownMenu';
import { Table, proportional, type TableColumn } from '@astryxdesign/core/Table';
import {
  ArrowsRightLeftIcon,
  ArrowUpTrayIcon,
  BellIcon,
  BookOpenIcon,
  ClipboardDocumentListIcon,
  Squares2X2Icon,
  PaperAirplaneIcon,
  ChartBarIcon,
  UsersIcon,
  UserGroupIcon,
  DocumentDuplicateIcon,
  QueueListIcon,
  Cog6ToothIcon,
  ArrowRightOnRectangleIcon,
  MoonIcon,
  SunIcon,
  ChevronUpIcon,
  DevicePhoneMobileIcon,
} from '@heroicons/react/24/outline';
import { useAppearance } from '../app/appearance-context';
import { signInDestination } from '../app/sign-in-destination';
import { useAuth } from '../app/auth-context';
import { isLocalTestDevicesPath, localTestDevicesPath } from '../app/local-test-devices';
import { data, errorMessage } from '../lib/api/client';
import type { Application } from '../lib/api/types';
import { Failure, Loading, Status } from '../components/ui/Feedback';
import { PageFrame } from '../components/ui/PageFrame';
import { Link } from '@astryxdesign/core/Link';

import styles from './Workspace.module.css';
export function Workspace() {
  const auth = useAuth();
  const params = useParams();
  const location = useLocation();
  const appearance = useAppearance();
  const isMobile = useMediaQuery('(width < 768px)');
  const isCompact = useMediaQuery('(width < 360px)');
  const systemPrefersDark = useMediaQuery('(prefers-color-scheme: dark)');
  const sidebarCollapsed = appearance.sidebarCollapsed && !isMobile;
  const selectedAppearance =
    appearance.appearance === 'system'
      ? systemPrefersDark
        ? 'dark'
        : 'light'
      : appearance.appearance;
  const [mobileOpen, setMobileOpen] = useState(false);
  const [logoutError, setLogoutError] = useState('');
  const [leaving, setLeaving] = useState(false);
  const profile = useQuery({
    queryKey: ['profile'],
    queryFn: ({ signal }) =>
      data<{ name: string; email: string; role_name: string; is_active: boolean }>(
        '/profile',
        signal,
      ),
    enabled: auth.authenticated(),
  });
  const application = useQuery({
    queryKey: ['application', params.appId],
    queryFn: ({ signal }) => data<Application>(`/apps/${params.appId}`, signal),
    enabled: auth.authenticated() && !!params.appId,
  });
  async function logout() {
    if (leaving) return;
    setLeaving(true);
    setLogoutError('');
    try {
      if (!(await auth.logout())) setLeaving(false);
    } catch (error) {
      setLogoutError(errorMessage(error));
      setLeaving(false);
    }
  }
  if (auth.session.isPending) return <Loading />;
  if (auth.session.isError)
    return <Failure error={auth.session.error} retry={() => void auth.session.refetch()} />;
  if (!auth.authenticated()) {
    const returnTo = signInDestination(`${location.pathname}${location.search}${location.hash}`);
    return <Navigate to="/login" state={{ returnTo }} replace />;
  }
  const appBase = `/apps/${params.appId}`;
  const showRealFCMTools = isLocalTestDevicesPath(`${appBase}/test-devices`);
  const canReadAudit =
    profile.data?.is_active && ['SUPER_ADMIN', 'ADMIN'].includes(profile.data.role_name);
  const appSections = [
    {
      title: 'Operations',
      items: [
        { label: 'Overview', path: `${appBase}/overview`, icon: ChartBarIcon },
        { label: 'Campaigns', path: `${appBase}/campaigns`, icon: PaperAirplaneIcon },
        { label: 'Delivery logs', path: `${appBase}/logs`, icon: QueueListIcon },
      ],
    },
    {
      title: 'Campaign setup',
      items: [
        { label: 'Templates', path: `${appBase}/templates`, icon: DocumentDuplicateIcon },
        { label: 'Audience & devices', path: `${appBase}/audience`, icon: UsersIcon },
        { label: 'Segments', path: `${appBase}/segments`, icon: UserGroupIcon },
        ...(showRealFCMTools
          ? [{ label: 'Test Devices', path: localTestDevicesPath, icon: DevicePhoneMobileIcon }]
          : []),
      ],
    },
    {
      title: 'Application',
      items: [
        { label: 'Upload history', path: `${appBase}/uploads`, icon: ArrowUpTrayIcon },
        { label: 'Application settings', path: `${appBase}/settings`, icon: Cog6ToothIcon },
        ...(canReadAudit
          ? [{ label: 'Activity audit', path: `${appBase}/audit`, icon: ClipboardDocumentListIcon }]
          : []),
      ],
    },
  ];
  const appName = application.data?.name;
  const host = ['localhost', '127.0.0.1', '[::1]'].includes(window.location.hostname)
    ? 'Local workspace'
    : window.location.host;
  const applicationLink = params.appId && (
    <VStack maxWidth={isMobile ? '46vw' : '24rem'}>
      <Button
        label={appName ? `Switch application: ${appName}` : 'Choose application'}
        href="/apps"
        variant="secondary"
        width="100%"
        icon={<Icon icon={ArrowsRightLeftIcon} size="sm" />}
      >
        <Text maxLines={1}>{appName ?? 'Applications'}</Text>
      </Button>
    </VStack>
  );
  const collapseLabel = sidebarCollapsed ? 'Expand sidebar' : 'Collapse sidebar';
  const nav = (
    <SideNav
      collapsible={{
        isCollapsed: sidebarCollapsed,
        onCollapsedChange: appearance.setSidebarCollapsed,
        hasButton: false,
      }}
      topContent={
        isMobile ? (
          appName && <SideNavHeading heading={appName} subheading={application.data?.key} />
        ) : (
          <HStack
            hAlign={sidebarCollapsed ? 'center' : 'end'}
            paddingInline={2}
            paddingBlockStart={2}
          >
            <Tooltip content={collapseLabel} placement="below">
              <SideNavCollapseButton aria-label={collapseLabel} />
            </Tooltip>
          </HStack>
        )
      }
      footer={
        <VStack gap={1} paddingBlock={2} paddingInline={sidebarCollapsed ? 2 : 0}>
          <Divider />
          <DropdownMenu
            placement="above"
            presentation="adaptive"
            renderTrigger={(triggerProps) => (
              <Button
                {...triggerProps}
                aria-controls={
                  triggerProps['aria-expanded'] ? triggerProps['aria-controls'] : undefined
                }
                label={
                  sidebarCollapsed
                    ? 'Account menu'
                    : `Account menu: ${profile.data?.name ?? 'Staff'} ${profile.data?.email ?? ''}`.trim()
                }
                tooltip={sidebarCollapsed ? (profile.data?.name ?? 'My account') : undefined}
                variant="ghost"
                width="100%"
                className={sidebarCollapsed ? undefined : styles.accountTrigger}
                isIconOnly={sidebarCollapsed}
                isDisabled={leaving}
                icon={
                  sidebarCollapsed ? (
                    <Avatar name={profile.data?.name ?? 'Staff'} size="sm" />
                  ) : undefined
                }
              >
                {!sidebarCollapsed && (
                  <HStack width="100cqw" gap={3} vAlign="center">
                    <Avatar name={profile.data?.name ?? 'Staff'} size="sm" />
                    <StackItem size="fill">
                      <VStack gap={0} hAlign="stretch">
                        <Text weight="semibold" maxLines={1}>
                          {profile.data?.name ?? 'Staff account'}
                        </Text>
                        <Text type="supporting" color="secondary" maxLines={1}>
                          {profile.data?.email ?? 'Account settings'}
                        </Text>
                      </VStack>
                    </StackItem>
                    <StackItem size="static">
                      <Icon icon={ChevronUpIcon} size="sm" />
                    </StackItem>
                  </HStack>
                )}
              </Button>
            )}
            items={[
              {
                label: 'My account',
                href: '/apps/settings',
                icon: Cog6ToothIcon,
                onClick: () => setMobileOpen(false),
              },
              {
                label: leaving ? 'Signing out…' : 'Sign out',
                icon: ArrowRightOnRectangleIcon,
                onClick: () => void logout(),
                isDisabled: leaving,
              },
            ]}
          />
          {logoutError && (
            <Banner status="error" role="alert" title="Sign-out failed" description={logoutError} />
          )}
        </VStack>
      }
    >
      {!params.appId && (
        <SideNavItem
          label="Applications"
          icon={Squares2X2Icon}
          isSelected={location.pathname === '/apps'}
          href="/apps"
          onClick={() => setMobileOpen(false)}
        />
      )}
      {params.appId &&
        appSections.map(({ title, items }) => (
          <SideNavSection key={title} title={title}>
            {items.map((item) => (
              <SideNavItem
                key={item.path}
                label={item.label}
                icon={item.icon}
                isSelected={
                  location.pathname === item.path || location.pathname.startsWith(`${item.path}/`)
                }
                isDisabled={application.data ? application.data.status !== 'ACTIVE' : false}
                href={item.path}
                onClick={() => setMobileOpen(false)}
              />
            ))}
          </SideNavSection>
        ))}
      {profile.data?.is_active && profile.data.role_name === 'SUPER_ADMIN' && (
        <SideNavSection title="Administration">
          <SideNavItem
            label="Manage staff"
            icon={UsersIcon}
            isSelected={location.pathname.startsWith('/apps/admin/staff')}
            href={'/apps/admin/staff'}
            onClick={() => setMobileOpen(false)}
          />
          <SideNavItem
            label="Application registry"
            icon={Squares2X2Icon}
            isSelected={location.pathname.startsWith('/apps/admin/applications')}
            href={'/apps/admin/applications'}
            onClick={() => setMobileOpen(false)}
          />
        </SideNavSection>
      )}
      <SideNavSection title="Help">
        <SideNavItem label="API reference" icon={BookOpenIcon} href="/docs/" />
      </SideNavSection>
    </SideNav>
  );
  return (
    <AppShell
      contentPadding={0}
      mobileNav={{ isOpen: mobileOpen, onOpenChange: setMobileOpen }}
      topNav={
        <TopNav
          heading={
            <TopNavHeading
              heading={isCompact && params.appId ? undefined : 'hello.'}
              headingHref="/apps"
              logoLabel="hello."
              logo={<Icon icon={BellIcon} size="lg" />}
            />
          }
          startContent={!isMobile ? applicationLink : undefined}
          endContent={
            <HStack gap={2} vAlign="center">
              {isMobile && applicationLink}
              {!isMobile && (
                <VStack maxWidth="16rem">
                  <Text type="supporting" color="secondary" maxLines={1}>
                    {host}
                  </Text>
                </VStack>
              )}
              <IconButton
                label={selectedAppearance === 'dark' ? 'Use light mode' : 'Use dark mode'}
                variant="ghost"
                icon={<Icon icon={selectedAppearance === 'dark' ? SunIcon : MoonIcon} size="sm" />}
                onClick={() =>
                  appearance.setAppearance(selectedAppearance === 'dark' ? 'light' : 'dark')
                }
              />
            </HStack>
          }
        />
      }
      sideNav={nav}
    >
      {params.appId && application.isPending ? (
        <PageFrame title="Loading application">
          <Loading />
        </PageFrame>
      ) : application.isError ? (
        <PageFrame title="Application unavailable">
          <Failure error={application.error} retry={() => void application.refetch()} />
        </PageFrame>
      ) : params.appId && application.data?.status !== 'ACTIVE' ? (
        <PageFrame title="Application unavailable">
          <EmptyState
            title={`${application.data?.name ?? 'This application'} is not active`}
            description="Campaigns are available when the application is active."
            actions={
              <Button
                label="Back to applications"
                href="/apps"
                onClick={() => setMobileOpen(false)}
              />
            }
          />
        </PageFrame>
      ) : (
        <Suspense fallback={<Loading />}>
          <Outlet key={location.pathname} />
        </Suspense>
      )}
    </AppShell>
  );
}
export default function Applications() {
  const [page, setPage] = useState(1);
  const query = useQuery({
    queryKey: ['applications', page],
    queryFn: ({ signal }) =>
      data<{ items: Application[]; total: number }>(`/apps?page=${page}&limit=20`, signal),
  });
  const columns: TableColumn<Application>[] = [
    {
      key: 'name',
      header: 'Application',
      width: proportional(2, { minWidth: 200 }),
      renderCell: (app) => (
        <Link href={`/apps/${app.id}/campaigns`} weight="semibold">
          {app.name}
        </Link>
      ),
    },
    {
      key: 'key',
      header: 'Key',
      width: proportional(1, { minWidth: 160 }),
      renderCell: (app) => <Text>{app.key}</Text>,
    },
    {
      key: 'status',
      header: 'Status',
      width: proportional(1, { minWidth: 120 }),
      renderCell: (app) => <Status value={app.status} />,
    },
  ];
  return (
    <PageFrame
      title="Choose application"
      description="Each application has its own campaigns and recipients."
      footer={
        !query.isPending && !query.isError && (!!query.data?.items.length || page > 1) ? (
          <HStack gap={3} wrap="wrap" hAlign="between" vAlign="center">
            <Text>Page {page}</Text>
            <HStack gap={2}>
              <Button
                label="Previous"
                size="sm"
                isDisabled={page === 1 || query.isFetching}
                onClick={() => setPage((value) => value - 1)}
              />
              <Button
                label="Next"
                size="sm"
                isDisabled={!query.data || page * 20 >= query.data.total || query.isFetching}
                onClick={() => setPage((value) => value + 1)}
              />
            </HStack>
          </HStack>
        ) : undefined
      }
    >
      {query.isPending ? (
        <Loading />
      ) : query.isError ? (
        <Failure error={query.error} retry={() => void query.refetch()} />
      ) : !query.data?.items.length ? (
        <ListEmptyState
          icon={Squares2X2Icon}
          title="No applications yet"
          description="Ask your administrator to grant application access."
          onFirstPage={page > 1 ? () => setPage(1) : undefined}
        />
      ) : (
        <Table density="balanced" hasHover data={query.data.items} columns={columns} idKey="id" />
      )}
    </PageFrame>
  );
}
