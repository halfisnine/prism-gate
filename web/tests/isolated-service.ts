import { test as base } from '@playwright/test';
import { createServer } from 'node:net';
import { spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';
export { expect } from '@playwright/test';
export type { APIRequestContext, Page } from '@playwright/test';

// These tests require pristine state or change global settings. Give each test a
// real service and disposable database, independent of spec ordering or retries.
export const test = base.extend({
  baseURL: async ({}, use, info) => {
    const socket = createServer();
    await new Promise<void>(resolve => socket.listen(0, '127.0.0.1', resolve));
    const address = socket.address();
    if (!address || typeof address === 'string') throw Error('Unable to allocate isolated test port');
    const port = address.port;
    await new Promise<void>((resolve, reject) => socket.close(e => e ? reject(e) : resolve()));
    const child = spawn('python3', [fileURLToPath(new URL('../../scripts/test-server.py', import.meta.url))], {
      env: {...process.env, PRISMGATE_UI_TEST_PORT: String(port)}, stdio: ['ignore', 'pipe', 'pipe'],
    });
    let log = '', spawnError: Error | undefined;
    child.on('error', e => spawnError = e);
    const collect = (chunk: Buffer) => { log = (log + chunk).slice(-65536); };
    child.stdout.on('data', collect); child.stderr.on('data', collect);
    const stopped = new Promise<void>(resolve => child.once('close', () => resolve()));
    const url = `http://127.0.0.1:${port}`;
    try {
      const deadline = Date.now() + 15000;
      for (;;) {
        if (spawnError || child.exitCode !== null) throw Error('Isolated service stopped: ' + (spawnError?.message || log));
        try { if ((await fetch(url + '/healthz', {signal: AbortSignal.timeout(500)})).ok) break; } catch {}
        if (Date.now() > deadline) throw Error('Isolated service did not become healthy: ' + log);
        await new Promise(resolve => setTimeout(resolve, 50));
      }
      await use(url);
    } finally {
      child.kill('SIGTERM');
      let timer: ReturnType<typeof setTimeout> | undefined;
      await Promise.race([stopped, new Promise<void>(resolve => {timer = setTimeout(() => {child.kill('SIGKILL'); resolve();}, 15000);})]);
      clearTimeout(timer);
      if (info.status !== info.expectedStatus) await info.attach('isolated-service.log', {body: Buffer.from(log), contentType: 'text/plain'});
    }
  },
});
