"""Synchronous Olonghon REST client. Python 3.9+, standard library only."""
import json
from urllib.error import HTTPError
from urllib.parse import quote
from urllib.request import Request, urlopen


class OlonghonError(Exception):
    def __init__(self, status, message):
        super().__init__(message)
        self.status = status


class Olonghon:
    def __init__(self, base_url="http://127.0.0.1:8787", timeout=10):
        self.base_url = base_url.rstrip("/")
        self.timeout = timeout

    def _request(self, method, path, body=None):
        data = json.dumps(body).encode() if body is not None else None
        request = Request(self.base_url + path, data=data, method=method,
                          headers={"Content-Type": "application/json", "Accept": "application/json"})
        try:
            with urlopen(request, timeout=self.timeout) as response:
                return json.load(response)
        except HTTPError as err:
            message = err.read().decode(errors="replace")
            raise OlonghonError(err.code, message.strip()) from err

    def submit(self, operation_id, action, inputs):
        return self._request("POST", "/v1/operations", {"id": operation_id, "action": action, "input": inputs})

    def get(self, operation_id):
        return self._request("GET", "/v1/operations/" + quote(operation_id, safe=""))

    def get_conflict(self, operation_id):
        return self._request("GET", "/v1/operations/" + quote(operation_id, safe="") + "/conflict")

    def reconcile(self, operation_id):
        return self._request("POST", "/v1/operations/" + quote(operation_id, safe="") + "/reconcile")
