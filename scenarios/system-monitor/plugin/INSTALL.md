# Vega snapshot for Linux

Use this on a computer where Vega is already running in personal local
mode. The assistant can see aggregate CPU, memory, disk and GPU usage and
observation times. Enable this tool only for an assistant you trust with
these readings.

1. Check the archive SHA-256 against the digest from a trusted release.
   Extract it in a new folder. Run `sh plugin/install.sh` there. The
   installer checks the binary, works offline and leaves other files alone.
2. Run `vrooli scenario port system-monitor API_PORT` on the same computer
   or get the API port from your Vega administrator. Configure your
   assistant's stdio MCP entry to run the absolute path to
   `~/.local/bin/vega-snapshot` with the environment variable
   `VEGA_API_PORT` set to that number. A plugin host that runs the bundled
   mcp.json directly needs the same variable.
3. In a new session, ask for a reading from `vega-snapshot`. Compare the
   time and usage with Vega Overview. Check the port again if Vega moves.
   This client can only use loopback. It has no sign-in or remote mode.

To remove the tool, disable the entry in your assistant and remove the
installed executable. The installer refuses to replace a different binary.
For upgrades move your previous copy aside first.
