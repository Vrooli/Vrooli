# CLI Commands

Everything the screens can do, the terminal can do, for a person and for a program.
Both ask the same server, so they cannot differ.

Run `vrooli-onboarding <group> --help` for the current flags. This page carries
the contract, not the flag list.

## The library

The same list, plans and yes as the screens. Every command takes `--json` for the
full typed answer and `--target "<computer>"` for another computer.

```bash
vrooli-onboarding library overview # includes resolved installation state root and source
vrooli-onboarding library list --shelf yours --query "mail"
vrooli-onboarding library show "<app>"
vrooli-onboarding library parts
vrooli-onboarding library open "<app>"
vrooli-onboarding library plan --add "<app>" --mode "<app>"=when_needed
vrooli-onboarding library apply --plan-id "<plan-id>" --plan-digest "<digest>"
vrooli-onboarding library change "<change-id>" --wait
vrooli-onboarding library changes
vrooli-onboarding library world
vrooli-onboarding library set-world --house "<house>" --place "<place>" --light dusk --try
```

`plan` changes nothing. It prints what will be different, what is lost, what is
in the way, and the exact `apply` command. Say what you want with any mix of
these flags, each as often as needed:

| Flag | Wish |
|---|---|
| `--add <app>` | Set up this app. Repeat after a failed start to start a stopped `always_on` app without changing its settings. |
| `--mode <app>=always_on\|when_needed\|put_away` | How it runs |
| `--restart <app>` | Start it again |
| `--update <app>`, `--go-back <app>` | A newer version, or the one before |
| `--go-back-to <app>=<copy>`, `--delete-kept <app>=<copy>` | A copy of the app that you changed and kept: use it, or delete it |
| `--delete-kept-data <app>=<copy>` | One kept copy of what you made is deleted, also when the app is gone |
| `--without-copy <app>` | Goes with adding, updating or going back: allow it although there is no room to copy what you made first |
| `--try-again <app>` | Goes with adding or updating: try the version again that was used here and then failed |
| `--go-back-with-data <app>=<copy>`, `--remove-using-data <app>=<copy>` | The version before, with an earlier copy of what you made |
| `--remove <app>`, `--remove-with-data <app>` | Remove it, and keep or delete what was made with it |
| `--part <part>=on\|off` | A shared part |
| `--room <app>=<kind>` | Another room |
| `--keep-mine <app>=<version>` | Keep your own copy, and stop asking about that new version |
| `--remove-part <part>` | Take a shared part away and keep what is stored in it |
| `--remove-part-with-data <part>` | Also delete what is stored. Refused for now: nothing can do it yet |
| `--rule <rule>=<value>` | A house rule |
| `--tidy` | Give every room a new place, without gaps |

A plan is good for 15 minutes and for the computer as it was. When something
changed, `apply` refuses and you plan again. `apply` needs a person who may
write; an agent can plan and has to ask for the yes.

`plan` ends with exit code 2 when something is in the way, and `change` when a
step was not done. The answer is printed first, also with `--json`. `change`
prints the `plan` command that goes back. `changes` lists what was changed here,
newest first, 20 at a time.

`AwaitChange` has no command: `change --wait` follows a change to its end.

## Keys

```bash
vrooli-onboarding keys list
vrooli-onboarding keys check "<key>"
```

`keys list` shows the keys a person brings, who wants them, and whether they are
here. With `--key <key>` it shows that one, also when no app in use asks for it. `keys check` uses a stored key once at its own provider, with a question that
costs nothing. Neither prints a value. To store one, use `credentials provision`.

## The setup

The paragraph that describes this computer. The library makes the change, so a
setup is planned here and approved with `library apply`. Save the JSON from `setup export` as `setup.json` to use it with `setup plan --file`.

```bash
vrooli-onboarding setup start
vrooli-onboarding setup show
vrooli-onboarding setup wants
vrooli-onboarding setup plan --want "<wish>"
vrooli-onboarding setup export --json
vrooli-onboarding setup plan --file setup.json
vrooli-onboarding setup recovery
vrooli-onboarding setup practice
vrooli-onboarding setup leaving
vrooli-onboarding setup update-apps
```

`setup start` is the first day without a window. It says what is here, asks what you
want, shows what would change, and asks one yes. Then it follows the change, names a
key that is still missing, and gives the address of the first app. When a computer is
set up already it says so. Without somebody at the keyboard it changes nothing, and
prints the commands instead. `--want <wish>` answers the first question.

Planning what was just exported changes nothing. A file with a word we do not know
is refused. `setup show` lists the answers. To review a rule change, run
`vrooli-onboarding library plan --rule ask-before-paying=on`. This rule asks
before coding agents run commands that look like payments. Provider charges
for running models are separate. A temporary pause or unknown setting stays
out of the exported file. `practice` puts a copy back in a safe place and touches
nothing in use. `leaving` only describes: it prints what the removal record owns, what stays,
what cannot be undone, and the line that freezes a plan. Pass `--keep-data` to
`vrooli uninstall --plan` to keep customer work, keys and backups; the onboarding
API defaults keep-data on when it is unset. The onboarding screen freezes one
plan, rechecks it read-only on confirmation, and only after a separate explicit
irreversible approval executes the managed removal through the cliinstall owner
and independently observes what remains. It shows retained items, can retry the
same frozen plan after a partial or interrupted stop, and offers the guarded
terminal lines only as a fallback when an entry class cannot be managed or
checked here. On packaged desktop Cepheus the desktop app itself stays protected, while a verified separately owned managed runtime can be reviewed and removed through the managed runtime owner without shell commands, keeping app data and refusing in-use, damaged, legacy or external installations. See `docs/concepts/LEAVING.md` for supported paths and constraints.

`update-apps` is what the clock runs for the rule "Updates". It updates one app after
the other, and leaves an app alone that was changed here. An app that waits for a
person, for example because there is no room to copy what was made with it, is left
out and named with the reason. It ends with exit code 2 when an update did not work.

## First jobs

Choose one decision after review. Use `keep` to apply the changes, `discard` to throw away the copy, or `undo` to reverse a kept result.

```bash
vrooli-onboarding job form "<app>"
vrooli-onboarding job start --job fix-tests --choice project=sums --choice what=tell --wait
vrooli-onboarding job start --job fix-tests --choice project=sums --choice what=fix --choice who="<helper>" --wait
vrooli-onboarding job show "<run>" --wait
vrooli-onboarding job decide "<run>" keep
vrooli-onboarding job stop "<run>"
vrooli-onboarding job repeat --job fix-tests --choice project=sums --choice what=tell --at 02:00 --day sun
vrooli-onboarding job repeats
vrooli-onboarding job remove-repeat "<repeat>"
```

`form` prints the job paragraph, each choice and a suggested command when
the job can run. Replace `sums` with the project path shown in the form,
relative to your home folder. Quote the whole answer if it contains spaces,
as in `--choice 'project=my app'`.

`what=tell` runs the tests on a copy without a coding agent. For a fix, use
an available `who` value from the form. Any helper that may cost extra requires
an explicit choice, including for repeats. An enabled repeat is saved only when
its safe copy is ready and, for a fix, its agent service and worker are ready;
`--off` or `remove-repeat` still stops it when they are unavailable. A repeat
stops if its helper's role or cost category changes. Review it before scheduling
again.

`start --wait` ends with exit code 2 when the job failed. A job that waits
for your decision did not fail. If Agent Manager needs your approval, review
the changes there and use `job show` again to see the result.

## Your computers

```bash
vrooli-onboarding computers list
vrooli-onboarding computers invite
vrooli-onboarding computers knocks
vrooli-onboarding computers answer "<id>" --level look_only
vrooli-onboarding computers answer "<id>" --no
vrooli-onboarding computers queue --target "<computer>" --mode "<app>"=put_away
vrooli-onboarding computers waiting
vrooli-onboarding computers cancel "<id>"
vrooli-onboarding computers plan-move "<app>" --to "<computer>"
vrooli-onboarding computers move --plan-id "<id>" --plan-digest "<digest>"
vrooli-onboarding computers moving "<move>" --wait
vrooli-onboarding computers set-level "<computer>" --level look_only
vrooli-onboarding computers give-back "<computer>" --name "<its name>"
vrooli-onboarding computers forget "<computer>" --name "<its name>"
```

`invite` prints the release, installer and Bridge address and the commands
for a minimal, look-only installation. It includes no secret. Review the
[installation and access details](../concepts/INTEGRATIONS.md#connecting-another-computer).
Compare the request ID, key fingerprint and three words before answering.
Choose `--level look_only` to grant Vrooli and Bridge reads for a new computer.
Broader grants require choosing `run_jobs` or `anything`. Use `--no` to decline.

`queue` takes the same
flags as `library plan`. `plan-move` ends with exit code 2 when something is in the
way, and `moving` when the move went back. Repeat `give-back` without a name until it
says that the computer is gone; only then has the bill ended.

For an existing connection, `set-level --level look_only` grants reads across
apps, and `--level anything` allows full control. A separate local limit can
only be lifted on the other computer. Use `ask-for-more` to send the request
and `asked` to read the answer.

`nearby`, `join` and `restart` exist, and say what to do instead until Vrooli Bridge
can do them.

## A list for another computer

```bash
vrooli-onboarding handoff apply --selection selection.json --json
vrooli-onboarding handoff get --reference "<reference>" --json
```

`handoff apply` sets up what a file names. Bridge runs it on a computer that it sets
up, and any script can:

```json
{"schema_version": "v1", "scenarios": ["<app>"], "optional_resources": ["<part>"], "operating_mode": {"<app>": "when_needed"}}
```

What the apps need comes along by itself. It prints one line of JSON with a row for
each thing: `id`, `kind`, `name`, `disposition`, `error` and `remediation`. It ends
with 0 when everything is there, also when it was there before, and with 1 when
something is in the way or a step failed. Running it again is safe.

A computer with an older Vrooli that still sends `wizard commit` is told to update
first, and nothing is changed.

`handoff get` reads the choices that were left for a computer.

## Credentials

```bash
printf '%s' "$VALUE" | vrooli-onboarding credentials provision --logical-id "<logical-id>" --field "<field>"
vrooli-onboarding credentials doctor
vrooli credentials store status
printf '%s' "$PASSPHRASE" | vrooli credentials store init
printf '%s' "$PASSPHRASE" | vrooli credentials store unlock
printf '%s\n%s\n' "$CURRENT" "$NEW" | vrooli credentials store change-passphrase
printf '%s' "$PASSPHRASE" | vrooli credentials store rewrap
```

A value is read from standard input only. There is no flag for one: other programs
can read the arguments of a command, and the shell keeps them. The store commands
follow the same rule.

No command shows a value. A person can see one key once, on its own page.

`secrets-manager` owns credential lifecycle beyond provisioning: listing
declarations, keyring inspect and repair, and recovery-bundle export and
restore. Onboarding does not duplicate that surface.

On a host with no graphical session — a VPS, a CI runner, a headless bundle host
— no native store exists, so initialize the encrypted file store once before
provisioning anything. `doctor` names this condition explicitly; see
[troubleshooting](../guides/troubleshooting.md).

## Host tools and safeguards

```bash
vrooli-onboarding host list
vrooli-onboarding host set-config --name "<safeguard>" --key "<k>" --value-json "<json>"
```

`host list` shows `risk`, `privilege`, `bundling`, and supported platforms before
a choice, because a safeguard modifies host state. `set-config` validates against
the safeguard manifest's own schema and rejects an invalid value with the failing
path named.

## Is it ready

```bash
vrooli-onboarding readiness --json
vrooli-onboarding status
```

`readiness` looks at everything that the chosen apps need: keys, tools, protections
and the key store. It names each thing that is missing, why, and what to do. It ends
with 2 while something needed is missing, or not known. Something optional is listed
too, and does not count. `status` only says whether the server answers.

## Questions from an engine

```bash
vrooli-onboarding operator inputs
vrooli-onboarding operator resolve-inputs
```

Some engines ask a person for one thing, such as a place for a backup. `inputs` lists
what waits.

## Operator state

```bash
vrooli-onboarding operator show --json
vrooli-onboarding operator patch --body-file "<patch-file>" --json
```

`patch` sends an [RFC 7386](https://www.rfc-editor.org/rfc/rfc7386) JSON Merge
Patch. Only the named fields change; everything else in the stored document is
preserved, including fields this binary does not model. A `null` removes a key.

Use it for a setting that has no screen and no other command. For how an app runs,
use `library plan`: it says what else changes.

## Words, and where to change something

```bash
vrooli-onboarding glossary --query "<query>"
vrooli-onboarding configuration-search --query "<query>"
```

`configuration-search` says on which screen something is changed.

## Retired

| Command | Replacement |
|---|---|
| `wizard run`, `apply start` | `setup start`, or `library plan` and `library apply` |
| `wizard commit`, `--auto-start --selection` | `handoff apply --selection <file>` |
| `wizard export` | `setup export` |
| `wizard core-set` | `library plan --mode <app>=always_on`. What is kept on follows from the modes |
| `scenarios list`, `closure`, `union export`, `setup-order` | `library list`, `library show <app>`, `library parts` |
| `profiles` | `setup wants` |
| `capabilities` | `operator inputs` |
| `apply status`, `apply cancel` | `library change <id>`. A plan says what it does before the yes |
| `acknowledge-degraded` | Nothing. Something optional stops nothing |
| `operator apply --body-file` | `operator patch --body-file` |
| `operator set-safeguard-config` | `host set-config` |

A command that targets a route the router does not register is a test failure,
not a runtime surprise.
