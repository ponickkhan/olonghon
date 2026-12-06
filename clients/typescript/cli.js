#!/usr/bin/env node
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const system = { darwin: 'darwin', linux: 'linux', win32: 'windows' }[process.platform];
const arch = { x64: 'amd64', arm64: 'arm64' }[process.arch];

if (!system || !arch) {
  console.error(`Bundled Olonghon CLI is unavailable for ${process.platform} ${process.arch}. Supported systems: Linux, macOS and Windows on x64 or ARM64.`);
  process.exitCode = 1;
} else {
  const suffix = system === 'windows' ? '.exe' : '';
  const binary = fileURLToPath(new URL(`./runtime/olonghon-${system}-${arch}${suffix}`, import.meta.url));
  const result = spawnSync(binary, process.argv.slice(2), { stdio: 'inherit' });
  if (result.error) {
    console.error(`Unable to start the bundled Olonghon CLI: ${result.error.message}`);
    process.exitCode = 1;
  } else if (result.signal) {
    process.kill(process.pid, result.signal);
  } else {
    process.exitCode = result.status;
  }
}
