export class OlonghonError extends Error {
  constructor(status, message) {
    super(message);
    this.name = 'OlonghonError';
    this.status = status;
  }
}

export class Olonghon {
  constructor(baseUrl = 'http://127.0.0.1:8787') {
    this.baseUrl = baseUrl.replace(/\/$/, '');
  }

  async request(method, path, data) {
    const response = await fetch(this.baseUrl + path, {
      method, headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: data === undefined ? undefined : JSON.stringify(data),
      signal: AbortSignal.timeout(10000)
    });
    if (!response.ok) throw new OlonghonError(response.status, (await response.text()).trim());
    return response.json();
  }

  submit(id, action, input) {
    return this.request('POST', '/v1/operations', { id, action, input });
  }

  get(id) {
    return this.request('GET', '/v1/operations/' + encodeURIComponent(id));
  }

  getConflict(id) {
    return this.request('GET', '/v1/operations/' + encodeURIComponent(id) + '/conflict');
  }

  reconcile(id) {
    return this.request('POST', '/v1/operations/' + encodeURIComponent(id) + '/reconcile');
  }
}
