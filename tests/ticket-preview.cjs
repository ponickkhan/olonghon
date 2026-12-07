// Exercise the same decision code that runs in the offline and hosted page.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const path = require("node:path");

const html = fs.readFileSync(path.join(__dirname, "../internal/ticketpreview/preview.html"), "utf8");
const script = html.match(/<script id="review-rules">([\s\S]*?)<\/script>/)[1];
const { assess, validate, shareURL, readSnapshot } = vm.runInNewContext(
  script + "\n;({ assess, validate, shareURL, readSnapshot })",
  { URL, TextEncoder, TextDecoder, btoa, atob }
);
const review = {
  version: 1, label: "Example", charge: 1000, date: "2026-01-14", source: "Ledger row 7",
  timeline: [], requested: null, limit: null,
  evidence: Object.fromEntries(["terms", "period", "settled"].map(key => [key, { state: "unknown", ref: "" }]))
};
const status = () => assess(validate(review))[0];
assert.equal(status(), "hold");
for (const item of Object.values(review.evidence)) {
  item.state = "yes";
  assert.throws(() => validate(review), /source/);
  item.ref = "Test source";
}
assert.equal(status(), "hold");
review.requested = 501;
review.limit = 500;
assert.equal(status(), "ineligible");
review.requested = 500;
assert.equal(status(), "eligible");
review.evidence.terms.state = "unknown";
assert.equal(status(), "hold");
review.evidence.terms.state = "yes";
review.evidence.period.state = "no";
assert.equal(status(), "ineligible");
review.evidence.period.state = "yes";
review.evidence.settled.state = "no";
assert.equal(status(), "ineligible");
review.requested = -1;
assert.throws(() => validate(review), /amount/);
console.log("Ticket preview decision checks passed.");

review.requested = 400;
review.label = "July review · café";
const record = validate({ ...review, privateExtra: "exclude from snapshot" });
const handoff = new URL(shareURL(record, "https://billing.example/tickets/preview?unused=test"));
assert.equal(handoff.search, "");
const reopened = readSnapshot(handoff.hash);
assert.equal(reopened.label, review.label);
assert.equal(reopened.privateExtra, undefined);
assert.equal(assess(reopened)[0], assess(review)[0]);
assert.throws(() => readSnapshot("#review=broken!"));
assert.throws(() => readSnapshot("#review=" + "a".repeat(9000)));
assert.equal(shareURL({...record, timeline: Array(150).fill({date: review.date, label: "record", source:"ledger"})}, handoff), null);
console.log("Review link round trip, validation and size checks passed.");
