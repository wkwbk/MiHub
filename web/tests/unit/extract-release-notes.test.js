import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';
import {
  extractLocalChangelog,
  extractLocalChangelogVersion,
  getReleaseNotesForTag,
} from '../../scripts/extract-release-notes.mjs';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const WEB_ROOT = path.resolve(__dirname, '../..');

describe('extract-release-notes script', () => {
  it('extracts version and unescaped localChangelog template literal', () => {
    const sample = `
      // 当前版本本地更新日志 (v2.3.4)
      const localChangelog = \`✨ **标题**
- 支持 \\\`/cron/subscriptions\\\` 调度\`;
    `;
    expect(extractLocalChangelogVersion(sample)).toBe('2.3.4');
    const notes = extractLocalChangelog(sample);
    expect(notes).toContain('✨ **标题**');
    expect(notes).toContain('`/cron/subscriptions`');
    expect(notes).not.toContain('\\`');
  });

  it('returns notes for the annotated changelog version tag and empty string for mismatched tag', () => {
    const source = fs.readFileSync(path.join(WEB_ROOT, 'src', 'stores', 'useVersionStore.ts'), 'utf8');
    const annotatedVer = extractLocalChangelogVersion(source);
    expect(annotatedVer).not.toBe('');

    const currentNotes = getReleaseNotesForTag(`v${annotatedVer}`);
    expect(currentNotes.length).toBeGreaterThan(0);

    const mismatchedNotes = getReleaseNotesForTag('v0.0.1');
    expect(mismatchedNotes).toBe('');
  });
});
