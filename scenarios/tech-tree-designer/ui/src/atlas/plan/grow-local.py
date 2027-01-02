"""Run one exported Atlas request through Program Runtime and print its local reply."""

import json
import subprocess
import sys
from pathlib import Path


def runtime(*args, source=None):
    command = ["program-runtime", *args, "--json"]
    result = subprocess.run(command, input=source, stdout=subprocess.PIPE, text=True, check=True)
    return json.loads(result.stdout)


def local_program(request):
    if request.get("profile") != "PROFILE_LOCAL_ONLY" or request.get("model") != "write.default":
        raise ValueError("Export a local request in Atlas first.")
    scope = json.loads(request["source"])
    if not 1 <= len(scope["slots"]) <= 8:
        raise ValueError("Narrow the scope to one through eight proposals.")
    # Bind exported data as literals. The profile, call limit and privacy class
    # belong to this runner, independent of any text supplied with the request.
    return f"""import json
reply = ai_gateway.inference.run(
    role='write.default', profile='PROFILE_LOCAL_ONLY', max_provider_calls=1,
    privacy_class='PRIVACY_CLASS_CONFIDENTIAL', privacy_provenance='atlas.local',
    source={json.dumps(scope)!r}, instruction={str(request['instruction'])!r},
    schema_json={json.dumps(request['schema'])!r},
    max_output_tokens={max(1, min(1024, int(request['max_output_tokens'])))})
print(json.dumps(reply.raw()))
"""


def main(path):
    source = local_program(json.loads(Path(path).read_text(encoding="utf-8")))
    provenance = "agent"
    session = runtime("sessions", "create", "--name", "atlas-grow", "--wall-budget", "310s")["session"]["id"]
    try:
        program = runtime(
            "programs", "submit", "--session-id", session,
            "--provenance", provenance, "--source-file", "-", source=source,
        )["program"]
        failure = program.get("failureDetail") or program.get("failure_detail")
        if failure or not program.get("stdout"):
            raise ValueError(failure or "No output returned by Program Runtime.")
        reply = json.loads(program["stdout"])
        if not reply.get("validated"):
            raise ValueError(reply.get("error") or "No validated reply was returned.")
        print(json.dumps(reply, ensure_ascii=False))
    finally:
        runtime("sessions", "delete", session, "--reason", "Atlas generation finished")


if __name__ == "__main__":
    try:
        main(sys.argv[1] if len(sys.argv) == 2 else "atlas-request.json")
    except (ValueError, KeyError, OSError, subprocess.CalledProcessError) as error:
        sys.exit(str(error))
