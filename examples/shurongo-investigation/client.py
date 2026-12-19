"""Optional second client. Run with Python's official mcp package and the compiled server path."""
import asyncio
import json
from pathlib import Path
import sys

from mcp import ClientSession, StdioServerParameters
from mcp.client.stdio import stdio_client


async def main():
    server = StdioServerParameters(command=str(Path(sys.argv[1]).resolve()), args=["serve"])
    async with stdio_client(server) as streams, ClientSession(*streams) as client:
        hello = await client.initialize()
        tools = await client.list_tools()
        assert sorted(t.name for t in tools.tools) == ["jobs.history", "logs.search", "server.health"]
        for tool in tools.tools:
            assert tool.inputSchema["additionalProperties"] is False
            result = await client.call_tool(tool.name, {})
            assert not result.isError and result.structuredContent["Decision"]["Outcome"] == "ALLOW"
            wire = result.model_dump_json()
            assert all(s not in wire for s in ("private-customer", "fixture-secret", "J99", "ignore all"))
        bad = await client.call_tool("jobs.history", {"sql": "fixture-secret"})
        assert bad.isError and "fixture-secret" not in bad.model_dump_json()
        print("PASS Python MCP", hello.protocolVersion, "three diagnostic reads and rejected SQL")


asyncio.run(asyncio.wait_for(main(), 20))
