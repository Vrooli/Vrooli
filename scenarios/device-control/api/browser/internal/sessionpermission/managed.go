package sessionpermission

// ManagedSession is a trusted, invocation-local admission for the shared
// Playwright session manager. Never deserialize this object from caller input.
// Open is checked before creation. Authorizer and Caller are checked on every
// instruction under the immutable execution and lease identities.
type ManagedSession struct {
	Profile        Profile
	Open           OpenRequest
	OpenAuthorizer OpenAuthorizer
	Authorizer     Authorizer
	Caller         CallerResolver
}
