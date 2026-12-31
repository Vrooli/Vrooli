"""Bounded example pack tool. Reads one JSON object on stdin, writes JSON on stdout."""
import json
import os
import sys

mode = sys.argv[1]
args = json.loads(sys.stdin.read() or "{}")
state_path = os.path.join(os.getcwd(), "fixture-state.json")
state = {}
if os.path.exists(state_path):
    with open(state_path) as handle:
        state = json.load(handle)

if mode == "state":
    prop = args["property"]
    if "value" in args:
        state[prop] = args["value"]
        with open(state_path, "w") as handle:
            json.dump(state, handle)
        print(json.dumps({"value": args["value"]}))
    else:
        print(json.dumps({"value": state.get(prop, "off")}))
elif mode == "sensor":
    print(json.dumps({"readings": [{"name": "temperature", "value": 21.5, "unit": "C"}]}))
else:
    sys.exit(2)
