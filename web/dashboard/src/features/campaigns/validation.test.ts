import { describe, it, expect } from 'vitest';
import { draftSchema } from './validation';
const valid = {
  title: 'Pengingat',
  body: 'Pesan',
  targets: [{ type: 'INDIVIDUAL', id: '9007199254740993' }],
};
describe('draft boundaries', () => {
  it('keeps IDs larger than JS safe integers as strings', () => {
    expect(draftSchema.parse(valid).targets[0]).toEqual(valid.targets[0]);
  });
  it('enforces title and message character limits, including emoji', () => {
    const title = '📨'.repeat(60);
    const body = 'é'.repeat(350);
    expect(draftSchema.safeParse({ ...valid, title, body }).success).toBe(true);
    expect(draftSchema.safeParse({ ...valid, title: title + 'a', body }).success).toBe(false);
    expect(draftSchema.safeParse({ ...valid, title, body: body + 'a' }).success).toBe(false);
  });
  it('also enforces the API byte limit for multi-code-point characters', () => {
    const title = '👩‍💻'.repeat(24);
    expect(draftSchema.safeParse({ ...valid, title }).success).toBe(false);
  });
  it('rejects duplicate or mixed broadcast targets', () => {
    expect(
      draftSchema.safeParse({ ...valid, targets: [...valid.targets, ...valid.targets] }).success,
    ).toBe(false);
    expect(
      draftSchema.safeParse({ ...valid, targets: [{ type: 'BROADCAST' }, ...valid.targets] })
        .success,
    ).toBe(false);
  });
  it('requires an audience and nonblank content', () => {
    expect(draftSchema.safeParse({ ...valid, targets: [] }).success).toBe(false);
    expect(draftSchema.safeParse({ ...valid, body: '   ' }).success).toBe(false);
  });
});
