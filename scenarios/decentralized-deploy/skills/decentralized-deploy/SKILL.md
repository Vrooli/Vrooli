---
name: "decentralized-deploy"
description: "Deploy a synthetic static reference site through the decentralized-deploy CLI, then inspect, resolve, renew, and tear down its task-owned local Kubo/IPNS lifecycle."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  status: "active"
  modes: ["tools"]
  tags: ["decentralized-deploy", "ipfs", "kubo", "ipns", "lifecycle"]
  requires:
    scenarios: ["decentralized-deploy"]
    commands: ["decentralized-deploy deployment deploy", "decentralized-deploy deployment resolve", "decentralized-deploy deployment renew", "decentralized-deploy deployment teardown"]
  origin:
    kind: "authored"
---

## Decentralized deployment

The current local path stores synthetic reference content with the managed
Kubo adapter and publishes an offline IPNS record in that deployment's owned
repository. It uses no compute for a static site. ENS and ArNS remain separate,
unimplemented gates in the broader CI1 mission.

| Need | Command |
|---|---|
| Deploy the static reference site locally | `decentralized-deploy deployment deploy --id=<stable-id> --name=<local-key-name> --storage-provider=kubo` |
| Verify the exact bytes through the scenario API | `decentralized-deploy deployment resolve <stable-id>` |
| Renew the local pin and IPNS record | `decentralized-deploy deployment renew <stable-id>` |
| Inspect the stored lifecycle receipt | `decentralized-deploy deployment get <stable-id>` |
| Remove task-owned local state | `decentralized-deploy deployment teardown <stable-id>` |

Run `decentralized-deploy deployment <command> --help` for the current flags.
Use unique IDs and local synthetic material. The Kubo IPNS path sets
`--allow-offline`; it does not publish a name to the public DHT. Teardown
removes the local signing key and task-owned Kubo repository. Other storage or
naming routes may have different effects and cleanup limits; inspect their
current contract before use.
