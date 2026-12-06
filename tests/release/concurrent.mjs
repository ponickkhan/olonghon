import assert from 'node:assert/strict';
import { createHash, randomUUID } from 'node:crypto';
import { Olonghon } from 'olonghon-sdk';

const clients = [8787, 8788].map(port => new Olonghon(`http://127.0.0.1:${port}`));
for (let round = 0; round < 10; round++) {
  const id = 'package-test-' + randomUUID();
  const inputs = { account: 'demo-account', units: 25 };
  const submit = (index, input) => clients[index % 2].submit(id, 'credits.issue.v1', input);
  const receipts = await Promise.all(Array.from({ length: 32 }, (_, i) => submit(i, inputs)));
  assert.ok(receipts.every(r => r.id === id && ['unknown', 'verified'].includes(r.status)));
  const [first, second] = await Promise.all(clients.map(client => client.get(id)));
  const key = createHash('sha256').update('demo-agent\0' + id).digest('hex');
  assert.deepEqual(first, second);
  assert.equal(first.status, 'verified');
  assert.equal(first.reference, 'credit-' + key);
  await assert.rejects(submit(1, { ...inputs, units: 26 }), { status: 409 });
  console.log(key);
}
