// Package principalsync is the engine behind `scenario-authenticator
// service-principals sync`: it reads the principals every scenario declares it
// consumes, works out what scenario-authenticator's configuration must gain,
// and on the operator's --apply writes that configuration, restarts the
// authenticator once if it changed, and issues every credential that is not
// issued yet.
//
// A declaration is a request. The profile it becomes is operator authority, so
// the engine never applies anything without --apply, always shows the exact
// audiences and scopes a profile would gain, and takes the issuers from the
// operator's configuration, never from a declaration.
//
// Applying is the operator's *policy*, not their identity: an identified agent
// run applies by default, obtaining the administrator token through the local
// owner exchange. The operator may turn delegation off
// (VROOLI_AGENT_SERVICE_PRINCIPAL_ADMIN=0), and only then may an agent run
// preview alone.
package principalsync
