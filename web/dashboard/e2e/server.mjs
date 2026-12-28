// Isolated end-to-end fixture. This process never contacts staging or a provider.
import { createServer } from 'node:https';
import { mkdtempSync, writeFileSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { execFileSync, spawn } from 'node:child_process';
import { createAdminFixture } from './admin-fixture.mjs';
const directory = mkdtempSync(join(tmpdir(), 'hello-dashboard-e2e-'));
const appId = '11111111-1111-4111-8111-111111111111';
const adminFixture = createAdminFixture();
const app = {
  id: appId,
  key: 'fixture-app',
  name: 'Aplikasi Uji',
  status: 'ACTIVE',
  revision: '1',
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
};
const fixtureUpdatedAt = '2026-01-01T00:00:00Z';
const campaigns = [
  {
    id: '9007199254740993',
    title: 'Pengingat jadwal layanan',
    body: 'Layanan tersedia kembali besok pukul 09.00.',
    status: 'DRAFT',
    updated_at: fixtureUpdatedAt,
    template_id: null,
    template_name: null,
    targets: [{ type: 'INDIVIDUAL', id: '42' }],
  },
];
campaigns.push({
  id: '9007199254740994',
  title: 'Pembaruan aplikasi',
  body: 'Pembaruan telah tersedia.',
  status: 'COMPLETED',
  updated_at: fixtureUpdatedAt,
  template_id: null,
  template_name: null,
  targets: [{ type: 'INDIVIDUAL', id: '42' }],
});
const reportCampaignId = '9007199254740994';
campaigns[1].targeted_users = 3;
campaigns.push({
  id: '9007199254740996',
  title: 'Archived service notice',
  targeted_users: 0,
  body: 'Service notice kept for audit.',
  status: 'COMPLETED',
  updated_at: fixtureUpdatedAt,
  archived_at: fixtureUpdatedAt,
  template_id: null,
  template_name: null,
  targets: [{ type: 'INDIVIDUAL', id: '42' }],
});
let retryCampaign;
const reportRecipients = Array.from({ length: 104 }, (_, index) => {
  const failed = index % 7 === 3 || index === 1;
  const pending = index % 13 === 5;
  const sent = !pending && (!failed || index === 1);
  return {
    user_id: String(1000 + index),
    external_id: index === 103 ? '=fixture-id' : String(260530 + index),
    sent_devices: index === 0 ? 2 : Number(sent),
    received_devices: sent && index % 5 !== 2 ? 1 : 0,
    failed_devices: failed ? 1 : 0,
    pending_devices: pending ? 1 : 0,
    failure_reasons: failed ? [index === 1 ? 'unregistered' : 'ttl_expired'] : [],
  };
});
const mixedRecipientDeliveries = [
  {
    id: '12345678-abcd-4000-8000-000000000001',
    installation_id: '12345678-abcd-4000-8000-000000000011',
    status: 'DELIVERED',
    sent_at: fixtureUpdatedAt,
    delivered_at: fixtureUpdatedAt,
  },
  {
    id: '12345678-abcd-4000-8000-000000000002',
    installation_id: '12345678-abcd-4000-8000-000000000022',
    status: 'FAILED',
    failure_reason: 'unregistered',
    sent_at: null,
    delivered_at: null,
  },
].map((row) => ({ ...row, user_id: '1001', external_id: '260531', opened_at: null }));
const reportDeliveries = [
  ...mixedRecipientDeliveries,
  ...reportRecipients
    .filter((row) => row.user_id !== '1001' && row.failed_devices > 0)
    .map((row) => ({
      id: `12345678-abcd-4000-8000-${row.user_id.padStart(12, '0')}`,
      user_id: row.user_id,
      external_id: row.external_id,
      installation_id: `12345678-abcd-4000-9000-${row.user_id.padStart(12, '0')}`,
      status: 'FAILED',
      failure_reason: row.failure_reasons[0],
      sent_at: null,
      delivered_at: null,
      opened_at: null,
    })),
];
const templates = [
  {
    id: '3',
    name: 'Pengingat',
    title_template: 'Pengingat layanan',
    body_template: 'Buka aplikasi untuk melihat informasi.',
    is_active: true,
  },
];
const segments = [{ id: '7', name: 'Segmen Uji', description: null }];
const members = new Map([['7', []]]);
const users = [
  {
    id: '42',
    external_id: 'fixture-recipient',
    name: 'Penerima Uji',
    email: null,
    status: 'ACTIVE',
  },
];
const sessions = new Set();
let sequence = 0;
function matchesSearch(url, ...values) {
  const term = url.searchParams.get('q')?.trim().toLowerCase() ?? '';
  return !term || values.some((value) => value?.toLowerCase().includes(term));
}
function send(response, status, data, message = status < 400 ? 'success' : 'not available') {
  response.writeHead(status, { 'Content-Type': 'application/json' });
  response.end(
    status === 204
      ? undefined
      : JSON.stringify({
          success: status < 400,
          message,
          data,
        }),
  );
}
writeFileSync(
  join(directory, 'cert.cnf'),
  '[req]\ndistinguished_name=dn\nx509_extensions=ext\nprompt=no\n[dn]\nCN=127.0.0.1\n[ext]\nsubjectAltName=IP:127.0.0.1\n',
);
execFileSync(
  'openssl',
  [
    'req',
    '-x509',
    '-newkey',
    'rsa:2048',
    '-nodes',
    '-days',
    '1',
    '-config',
    join(directory, 'cert.cnf'),
    '-keyout',
    join(directory, 'key.pem'),
    '-out',
    join(directory, 'cert.pem'),
  ],
  { stdio: 'ignore' },
);
const api = createServer(
  {
    key: readFileSync(join(directory, 'key.pem')),
    cert: readFileSync(join(directory, 'cert.pem')),
  },
  async (request, response) => {
    const url = new URL(request.url, 'https://127.0.0.1:8091');
    if (request.headers['x-api-key'] !== 'isolated-test-key') {
      send(response, 401, {});
      return;
    }
    const parts = [];
    for await (const part of request) parts.push(part);
    const text = Buffer.concat(parts).toString();
    let body;
    try {
      body = text ? JSON.parse(text) : {};
    } catch {
      send(response, 400, {});
      return;
    }
    if (url.pathname === '/api/v1/auth/login') {
      if (body.email !== 'staff@example.invalid' || body.password !== 'fixture-only') {
        send(response, 401, {});
        return;
      }
      const token = `fixture-access-${++sequence}`;
      sessions.add(token);
      send(response, 200, { access_token: token, refresh_token: `fixture-refresh-${sequence}` });
      return;
    }
    if (url.pathname === '/api/v1/auth/logout') {
      sessions.clear();
      send(response, 200, {});
      return;
    }
    if (!sessions.has((request.headers.authorization ?? '').replace('Bearer ', ''))) {
      send(response, 401, {});
      return;
    }
    if (adminFixture.handle(request, response, url, body, text)) return;
    if (url.pathname === '/api/v1/apps') {
      send(response, 200, { items: [app], total: 1, page: 1, limit: 20 });
      return;
    }
    if (url.pathname === `/api/v1/apps/${appId}`) {
      send(response, 200, app);
      return;
    }
    const base = `/api/v1/apps/${appId}`;
    if (url.pathname === `${base}/users/summary`) {
      send(response, 200, {
        total_users: users.length,
        users_with_active_devices: 1,
        active_devices: 1,
        matching_users: users.filter((item) =>
          matchesSearch(url, item.name, item.external_id, item.id),
        ).length,
      });
      return;
    }
    if (url.pathname === `${base}/users`) {
      send(response, 200, {
        items: users.filter((item) => matchesSearch(url, item.name, item.external_id, item.id)),
        next_after_id: null,
      });
      return;
    }
    if (url.pathname === `${base}/users/42`) {
      send(response, 200, users[0]);
      return;
    }
    if (url.pathname === `${base}/users/42/devices`) {
      send(response, 200, {
        items: [
          { id: '8', platform: 'ANDROID', is_active: true, last_seen_at: '2026-11-13T00:00:00Z' },
        ],
        next_after_id: null,
      });
      return;
    }
    if (url.pathname === `${base}/segments/import-preview` && request.method === 'POST') {
      const seen = new Set();
      const preview = { matched: [], duplicates: [], not_found: [] };
      for (const id of body.external_ids) {
        if (seen.has(id)) preview.duplicates.push(id);
        else if (users.some((user) => user.external_id === id)) preview.matched.push(id);
        else preview.not_found.push(id);
        seen.add(id);
      }
      send(response, 200, preview);
      return;
    }
    const directory = url.pathname
      .slice(base.length)
      .match(/^\/(templates|segments)(?:\/(\d+))?(?:\/members(?:\/(\d+))?)?$/);
    if (directory) {
      const collection = directory[1] === 'templates' ? templates : segments;
      const id = directory[2];
      const userID = directory[3];
      const item = collection.find((item) => item.id === id);
      if (id && !item) {
        send(response, 404, {});
        return;
      }
      if (url.pathname.includes('/members')) {
        const group = members.get(id) ?? [];
        if (userID) {
          const index = group.findIndex((member) => member.user_id === userID);
          if (request.method === 'PUT' && index < 0) {
            const user = users.find((user) => user.id === userID);
            group.push({ ...user, id: String(group.length + 1), user_id: userID });
          }
          if (request.method === 'DELETE' && index >= 0) group.splice(index, 1);
          members.set(id, group);
          send(response, 204);
          return;
        }
        send(response, 200, { items: group, next_after_id: null });
        return;
      }
      if (request.method === 'POST') {
        const created = { ...body, id: String(100 + collection.length) };
        if (directory[1] === 'segments' && body.external_ids) {
          const imported = users.filter((user) => body.external_ids.includes(user.external_id));
          members.set(
            created.id,
            imported.map((user, i) => ({ ...user, id: String(i + 1), user_id: user.id })),
          );
        }
        collection.push(created);
        send(response, 201, created);
        return;
      }
      if (request.method === 'PUT') {
        Object.assign(item, body);
        send(response, 200, item);
        return;
      }
      if (request.method === 'DELETE') {
        if (
          directory[1] === 'templates' &&
          campaigns.some((campaign) => campaign.template_id === id)
        ) {
          send(response, 409, null, 'template is still referenced');
          return;
        }
        collection.splice(collection.indexOf(item), 1);
        if (directory[1] === 'segments') members.delete(id);
        send(response, 204);
        return;
      }
      send(
        response,
        200,
        id
          ? item
          : {
              items: collection.filter((entry) => matchesSearch(url, entry.name, entry.id)),
              next_after_id: null,
            },
      );
      return;
    }
    if (url.pathname === `${base}/campaigns/report` && request.method === 'GET') {
      const start = url.searchParams.get('start_date');
      const end = url.searchParams.get('end_date');
      send(
        response,
        200,
        start <= '2026-01-01' && end >= '2026-01-01'
          ? [
              {
                id: '9007199254740993',
                title: 'Member update',
                status: 'COMPLETED',
                queued_at: '2026-01-01T10:00:00+07:00',
                counts: {
                  targeted_users: 3,
                  received_users: 2,
                  opened_users: 1,
                  failed_devices: 1,
                },
              },
            ]
          : [],
      );
      return;
    }
    if (url.pathname === `${base}/campaigns`) {
      if (request.method === 'POST') {
        const campaign = {
          ...body,
          id: String(100 + campaigns.length),
          status: 'DRAFT',
          updated_at: fixtureUpdatedAt,
          template_name: null,
        };
        campaigns.push(campaign);
        send(response, 201, { id: campaign.id, status: campaign.status });
        return;
      }
      const statusFilter = url.searchParams.get('status');
      const deliveryOnly = url.searchParams.get('delivery_only') === 'true';
      const archive = url.searchParams.get('archive');
      const statuses = ['QUEUED', 'PROCESSING', 'COMPLETED', 'FAILED'];
      const matches = campaigns.filter(
        ({ title, status, archived_at }) =>
          matchesSearch(url, title) &&
          (!statusFilter || status === statusFilter) &&
          (!deliveryOnly || statuses.includes(status)) &&
          (archive === 'archived'
            ? Boolean(archived_at)
            : !archived_at || (deliveryOnly && archive !== 'unarchived')),
      );
      if (deliveryOnly || url.searchParams.get('newest_first') === 'true')
        matches.sort((a, b) => (BigInt(a.id) > BigInt(b.id) ? -1 : 1));
      send(response, 200, {
        items: matches
          .slice(
            0,
            url.searchParams.get('newest_first') === 'true'
              ? Number(url.searchParams.get('limit'))
              : undefined,
          )
          .map(({ id, title, status, updated_at, targeted_users }) => ({
            id,
            title,
            status,
            updated_at,
            targeted_users,
          })),
        next_after_id: null,
      });
      return;
    }
    const match = url.pathname.match(/\/campaigns\/(\d+)(?:\/([\w-]+))?$/);
    if (match) {
      if (retryCampaign?.id === match[1] && !match[2] && request.method === 'GET') {
        send(response, 200, retryCampaign);
        return;
      }
      const index = campaigns.findIndex((item) => item.id === match[1]);
      if (index === -1) {
        send(response, 404, {});
        return;
      }
      const campaign = campaigns[index];
      if (match[2] === 'retry-failed' && campaign.id === reportCampaignId) {
        if (request.method === 'GET') {
          send(
            response,
            200,
            retryCampaign
              ? { eligible_devices: 0, retry_campaign_id: retryCampaign.id }
              : { eligible_devices: 15 },
          );
          return;
        }
        if (body?.expected_devices !== 15 && !retryCampaign) {
          send(
            response,
            409,
            {},
            'eligible failed devices changed; review the updated retry count',
          );
          return;
        }
        if (!retryCampaign) {
          retryCampaign = {
            ...campaign,
            id: '9007199254740995',
            status: 'QUEUED',
            retry_source_id: campaign.id,
            targets: [],
          };
        }
        send(response, 202, {
          id: retryCampaign.id,
          status: 'QUEUED',
          queued_at: fixtureUpdatedAt,
          deadline_at: '2026-01-01T01:00:00Z',
        });
        return;
      }
      if (match[2] === 'send' || match[2] === 'schedule') {
        if (campaign.title === 'Fixture acceptance') {
          campaign.status = 'QUEUED';
          send(response, 202, { id: campaign.id });
          return;
        }
        send(response, 503, {});
        return;
      }
      if (match[2] === 'statistics') {
        const hasReport = campaign.id === reportCampaignId && campaign.status === 'COMPLETED';
        send(response, 200, {
          schema_version: 1,
          snapshot_complete: hasReport,
          observation_coverage: 'reporting_devices_only',
          counts: hasReport
            ? {
                targeted_users: reportRecipients.length,
                provider_accepted_devices: reportRecipients.reduce(
                  (sum, row) => sum + row.sent_devices,
                  0,
                ),
                observed_devices: reportRecipients.reduce(
                  (sum, row) => sum + row.received_devices,
                  0,
                ),
                submission_failed_devices: reportRecipients.reduce(
                  (sum, row) => sum + row.failed_devices,
                  0,
                ),
                provider_accepted_users: reportRecipients.filter((row) => row.sent_devices > 0)
                  .length,
                observed_users: reportRecipients.filter((row) => row.received_devices > 0).length,
                submission_failed_users: reportRecipients.filter((row) => row.failed_devices > 0)
                  .length,
                opened_users: 39,
              }
            : null,
        });
        return;
      }
      if (match[2] === 'recipients' && campaign.id === reportCampaignId) {
        const after = Number(url.searchParams.get('after_id') ?? 0);
        const limit = Number(url.searchParams.get('limit') ?? 20);
        const field = `${url.searchParams.get('outcome')}_devices`;
        const matches = reportRecipients.filter(
          (row) =>
            Number(row.user_id) > after &&
            matchesSearch(url, row.external_id) &&
            (!url.searchParams.has('outcome') || row[field] > 0),
        );
        const items = matches.slice(0, limit);
        send(response, 200, {
          items,
          next_after_id: matches.length > limit ? items.at(-1).user_id : null,
        });
        return;
      }
      if (match[2] === 'deliveries' && campaign.id === reportCampaignId) {
        const owner = url.searchParams.get('user_id');
        const status = url.searchParams.get('status');
        const after = url.searchParams.get('after_id');
        const items = reportDeliveries.filter(
          (row) =>
            (!owner || row.user_id === owner) &&
            (!status || row.status === status) &&
            (!after || row.id > after),
        );
        send(response, 200, { items, next_after_id: null });
        return;
      }
      if (match[2] === 'deliveries' || match[2] === 'reads' || match[2] === 'recipients') {
        send(response, 200, { items: [], next_after_id: null });
        return;
      }
      if (request.method === 'PUT') {
        Object.assign(campaign, body);
        send(response, 200, { id: campaign.id, status: campaign.status });
        return;
      }
      if (request.method === 'DELETE') {
        campaigns.splice(index, 1);
        send(response, 204);
        return;
      }
      send(response, 200, campaign);
      return;
    }
    send(response, 404, {});
  },
);
writeFileSync(join(directory, 'api-key'), 'isolated-test-key', { mode: 0o600 });
writeFileSync(
  join(directory, 'dashboard.json'),
  JSON.stringify({
    origin: 'http://127.0.0.1:4173',
    upstream: 'https://127.0.0.1:8091',
    api_key_file: join(directory, 'api-key'),
    upstream_ca_file: join(directory, 'cert.pem'),
    listen_address: '127.0.0.1:4173',
    assets_directory: resolve('dist'),
    development: true,
    max_sessions: 100,
  }),
  { mode: 0o600 },
);
execFileSync('go', ['build', '-o', join(directory, 'dashboard'), './cmd/dashboard'], {
  cwd: resolve('../..'),
  stdio: 'inherit',
});
let bff;
api.listen(8091, '127.0.0.1', () => {
  bff = spawn(join(directory, 'dashboard'), {
    stdio: 'inherit',
    env: { ...process.env, HELLO_DASHBOARD_CONFIG: join(directory, 'dashboard.json') },
  });
  bff.on('exit', (code) => {
    if (code) process.exit(code);
  });
});
let closing = false;
function cleanup() {
  if (closing) return;
  closing = true;
  bff?.kill('SIGTERM');
  api.close();
  rmSync(directory, { recursive: true, force: true });
  setTimeout(() => process.exit(), 200).unref();
}
process.on('SIGINT', cleanup);
process.on('SIGTERM', cleanup);
process.on('exit', () => {
  bff?.kill('SIGTERM');
  rmSync(directory, { recursive: true, force: true });
});
