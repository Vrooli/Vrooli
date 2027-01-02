# Outstanding validation

| Question | Evidence required | What is insufficient |
|---|---|---|
| Is the vault isolated from ordinary runs? | Dedicated account on each supported OS, denied file and process access, recorded independent trials with invented credentials | A passphrase denial in a handler test |
| Did the owner receive and answer a phone request? | Delivery and decision on the intended device, followed by a protected sign-in and receipt | Notification Hub acceptance alone |
| Does the extension replace browser saving? | Installed extension and native host, login and update checks, operator daily-use trial | A popup fixture or simulated viewport |
| Can the operator recover? | Verified restore drill on a replacement host, including access to key material | A successful snapshot alone |
| Is account setup complete? | Physical recovery print and biometric enrollment on a supported device | A virtual platform authenticator and a one-page PDF read by software |
| Can someone understand an approval? | A newcomer answers accurately within 20 seconds and explains the decision, then finds one login among 300 faster with Find than with the picture | Timed automation and screen reader output |
| Does the picture work on mobile? | Physical iPhone, Android and Safari checks, plus an hour of battery measurement | Chrome touch emulation and WebGL fallback |
| Can an owner take over the same tab? | A supported shared session with a verified stop and return | Separate Device Control and owner Chrome sessions |
| Is distribution ready? | Operator-led name clearance and the release trust checks | A local build |

Keep real credentials outside these tests until the isolation gate passes. See [the account guide](../operations/VAULT-ACCOUNT.md) and [the job procedure](../operations/JOBS.md).
