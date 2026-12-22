import { readdirSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const ASSETS_DIR = resolve(__dirname, '../../../src/assets');
const STYLES_DIR = resolve(ASSETS_DIR, 'styles');

export function readStyleModule(name) {
  return readFileSync(resolve(STYLES_DIR, name), 'utf8');
}

export function readDesignSystemCss() {
  const mainCss = readFileSync(resolve(ASSETS_DIR, 'main.css'), 'utf8');
  const styleFiles = readdirSync(STYLES_DIR)
    .filter((file) => file.endsWith('.css'))
    .sort();
  return [mainCss, ...styleFiles.map((file) => readStyleModule(file))].join('\n');
}
