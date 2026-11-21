import { readFileSync } from 'node:fs';

const source = readFileSync(new URL('../internal/updatebundle/bundle.go', import.meta.url), 'utf8');
const installerBundleGeneration = Number(source.match(/^const InstallerBundleGeneration = ([1-9][0-9]*)\r?$/mu)?.[1]);
if (!Number.isSafeInteger(installerBundleGeneration)) {
  throw Error('Missing or invalid Go InstallerBundleGeneration constant');
}

export function workspaceIncludesInstaller(generation) {
  return generation >= installerBundleGeneration;
}
