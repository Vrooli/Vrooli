"""Run the Browser Use tools on the shared session before Playwright MCP continues it."""

import asyncio
import json

from .browser_use_adapter import ALLOWED_MODEL_TOOLS, AgentManagerTaskTransport, BrowserTools
from .test_harness_conformance import VECTOR, run_steps


async def main() -> None:
    session_id = VECTOR["session_id"]
    transport = AgentManagerTaskTransport(session_id, timeout_s=10)
    await run_steps(BrowserTools(transport, session_id), VECTOR["steps"][:3])
    print(json.dumps({"status": "completed", "tools": sorted(ALLOWED_MODEL_TOOLS)}))


if __name__ == "__main__":
    asyncio.run(main())
