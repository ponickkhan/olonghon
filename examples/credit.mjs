import { Olonghon } from '../clients/typescript/index.js';

const client = new Olonghon();
let receipt = await client.submit('example-credit', 'credits.issue.v1', { account: 'demo-account', units: 25 });
if (receipt.status === 'unknown') receipt = await client.reconcile(receipt.id);
console.log(receipt);
