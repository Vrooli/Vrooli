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
package principalsync
