# How Shurongo checks an agent’s request before it runs

[Shurongo Beta 12](https://github.com/ponickkhan/Shurongo/releases/tag/v0.1.1-beta.12) is a macOS SSH client. A developer can ask Claude Code or Codex a question in a linked chat while Shurongo holds the SSH credentials and decides which tools the agent can use.

> Check the production queue worker. Read its last 20 log lines and tell me why invoices are delayed.

<picture>
  <source media="(prefers-color-scheme: light)" srcset="agents-light.png">
  <img src="agents.png" alt="Shurongo’s Invoice service project shows the Codex request beside the production permissions for the queue worker.">
</picture>

In this sample project, the developer enabled Docker discovery and log reads under the **Balanced** policy. Container commands and changes stay off. The same question can involve three different decisions.

| Agent request | Decision | What happens |
| --- | --- | --- |
| Find the queue worker | **Allow** | Shurongo lists containers on the approved host and returns a short-lived reference for the worker. |
| Read 20 recent production log lines | **Ask** | The Mac shows the destination, container and time window. Denying stops the read. |
| Restart the container | **Block** | The project has no permission for this action. Approving the log read grants no restart access. |

[See the approval dialog](approval.png) · [Try the interactive walkthrough](https://ponickkhan.github.io/Shurongo/#new) · [Read the environment rules](https://github.com/ponickkhan/Shurongo/blob/v0.1.1-beta.12/docs/ProjectTools.md#read-logs-and-diagnose-a-container)

## Follow the request through the code

Shurongo ships a Go helper built from Olonghon with a Shurongo-specific adapter. The agent speaks MCP to the helper. The helper asks the Swift app for decisions over a [separate local connection](https://github.com/ponickkhan/Shurongo/blob/v0.1.1-beta.12/Sources/ProjectTools.swift#L150-L168). The agent cannot approve its own request through the tool arguments.

1. **Bind the target.** Shurongo gets the environment from a saved connection. Its [Docker session](https://github.com/ponickkhan/Shurongo/blob/v0.1.1-beta.12/Sources/AgentDocker.swift#L25-L70) keeps the full container ID locally. Each reference is single-use and expires after two minutes.
2. **Check the request.** The [Go adapter](https://github.com/ponickkhan/Shurongo/blob/v0.1.1-beta.12/ThirdParty/Olonghon/cmd/olonghon-mcp/actions.go#L27-L91) checks the target and action together, validates the fields and rejects extra arguments. The [Swift policy](https://github.com/ponickkhan/Shurongo/blob/v0.1.1-beta.12/Sources/OlonghonPolicy.swift#L128-L152) applies the environment and risk rules. For **Ask**, Shurongo presents a [native approval dialog](https://github.com/ponickkhan/Shurongo/blob/v0.1.1-beta.12/Sources/InvestigationApproval.swift#L77).
3. **Check again before execution.** The helper separates [request, dispatch and result](https://github.com/ponickkhan/Shurongo/blob/v0.1.1-beta.12/ThirdParty/Olonghon/cmd/olonghon-mcp/actions.go#L148-L188). Before a log read, [Shurongo rechecks the target](https://github.com/ponickkhan/Shurongo/blob/v0.1.1-beta.12/Sources/ProjectTools.swift#L299-L323) and runs the operation with its own SSH connection.
4. **Decide what can go back.** The [log reader](https://github.com/ponickkhan/Shurongo/blob/v0.1.1-beta.12/Sources/AgentDockerDiagnostic.swift#L69-L104) checks the container state and timestamps again, filters output and caps the response at 4 KiB. The [local audit trail](https://github.com/ponickkhan/Shurongo/blob/v0.1.1-beta.12/Sources/AgentAudit.swift) records the decision and outcome without the log text. Filtered output may still contain private information and can reach the AI provider.

## Run the bridge tests locally

In an empty directory, use Git and Go 1.27.5 to test the code from the release tag. The first run may download Go dependencies. The tests use local fixtures, so you can run them without a Claude or Codex account, Docker, SSH credentials or a production host.

```sh
git clone --depth 1 --branch v0.1.1-beta.12 https://github.com/ponickkhan/Shurongo.git Shurongo
cd Shurongo/ThirdParty/Olonghon
go test -count=1 -v ./...
```

Both Go packages should pass. Start with these three tests.

- [TestEnvironmentDispatch](https://github.com/ponickkhan/Shurongo/blob/v0.1.1-beta.12/ThirdParty/Olonghon/cmd/olonghon-mcp/actions_test.go#L12) rejects a production stop even though a development stop is permitted with approval. A declined request never reaches dispatch.
- [TestDockerDiagnosticEnvelopes](https://github.com/ponickkhan/Shurongo/blob/v0.1.1-beta.12/ThirdParty/Olonghon/cmd/olonghon-mcp/actions_test.go#L134) accepts a 50-line request and rejects 51 lines, continuous streaming and unexpected fields.
- [TestWorkflow](https://github.com/ponickkhan/Shurongo/blob/v0.1.1-beta.12/ThirdParty/Olonghon/internal/mcpworkflow/bridge_test.go#L44) starts a local MCP server, checks its call log for exactly one allowed call and ensures a changed tool definition goes back to **Ask**.

These tests exercise the Go bridge. The native dialog, Swift policy and live Docker checks run in the Mac app. See [Shurongo’s integration tests](https://github.com/ponickkhan/Shurongo/blob/v0.1.1-beta.12/docs/ProjectTools.md#maintainers) for that layer.

## Apply the pattern to your app

Start with a single read. For example, the [external MCP test](https://github.com/ponickkhan/Shurongo/blob/v0.1.1-beta.12/ThirdParty/Olonghon/internal/mcpworkflow/bridge_test.go#L60-L69) authorizes a deployment count for one target. Here is the rule inside its discovery loop.

```go
if e.Name == "deploy_count" {
    rules[e.Name] = Rule{e.Digest, "Allow", map[string]string{"target": "api"}}
}
```

The digest ties the rule to the reviewed tool definition. Both `api` and `jobs` are valid inputs, but the rule allows only `api`. The [test checks the server’s call log](https://github.com/ponickkhan/Shurongo/blob/v0.1.1-beta.12/ThirdParty/Olonghon/internal/mcpworkflow/bridge_test.go#L101-L110) to prove the rejected calls never reached it.

For a write such as promoting a release, keep the deployment credential in your app. Show the exact release and destination in your approval UI. Check both again before dispatch. If the reply gets lost, check the deployment service’s own record before considering a retry.

**For an existing HTTP API**, start with Olonghon’s [mapped HTTP connector](../../http-actions.md#map-an-existing-api) and [sample configuration](../../../examples/mapped-api/actions.json). The Python and npm SDKs provide the action runtime. Your app supplies any human approval UI.

**For an embedded MCP integration**, study the [bundled source](https://github.com/ponickkhan/Shurongo/tree/v0.1.1-beta.12/ThirdParty/Olonghon). Its [MCP workflow package](https://github.com/ponickkhan/Shurongo/blob/v0.1.1-beta.12/ThirdParty/Olonghon/internal/mcpworkflow/bridge.go#L194) handles external tools. The project adapter and native policy are specific to Shurongo. This internal Go package is not a public import or a feature of the released Python and npm SDKs.

Only calls through Shurongo follow its rules. Independent terminals, credentials and other tools have their own access. Revocation cannot undo work already dispatched. The bridge does not guarantee exactly-once execution or automatic recovery for arbitrary tools.

---

Screenshots and example code come from [Shurongo](https://github.com/ponickkhan/Shurongo). The images use sample data from [Shurongo’s Beta 12 walkthrough](https://github.com/ponickkhan/Shurongo/tree/66528de323afa9c01cc5e2756708973eebaaa1e4/site). © 2026 Shurongo contributors · [MIT license](LICENSE)
