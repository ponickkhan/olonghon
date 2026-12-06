import { Olonghon, type Receipt } from '../clients/typescript/index.js';

type Credit = {account: string; units: number};
const request: Promise<Receipt<Credit>> = new Olonghon().submit('test', 'credits.issue.v1', {account:'demo-account', units:25});
void request;
