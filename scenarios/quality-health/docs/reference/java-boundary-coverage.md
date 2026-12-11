# Java inter-scenario boundary coverage

The inter-scenario graph includes production Java under `scenarios/` through
`contractscan.ExtractJavaBoundaryEdges`. The extractor lexes Java tokens, so
comments, ordinary strings, Java text blocks, and test sources cannot create
edges. It recognizes Portal's catalog-selected navigation flow: a selected scenario identity is sent to
`ResolveApplication`, and the returned URL is loaded in a WebView. The target
stays `unknown` because Portal resolves it dynamically.

The current production Java census contains 16 Java files in Portal Android TV
and 2 in Device Control Android Capture. Five additional Portal Java files are
under `verification/`; they are tests and are excluded. Portal's API calls
address its configured Portal origin, its NSD calls discover Portal itself,
and Device Control's Android service calls are local. The catalog-to-WebView
flow is the only current inter-scenario Java boundary found.

The same scenario source census found no Kotlin, Rust, Ruby, PHP, C#, Swift, or
Dart sources. Shell and Bash sources remain covered by the existing shell
extractor. SQL files are database schemas and XML files are app/resource
manifests; neither contains scenario client or runner callsites.

This is a current-repository census, not a complete Java client parser. New
Java transport patterns or wrappers require extending the extractor and its
fixtures; the graph input digest ensures edits to existing Java production
sources invalidate the checked snapshot, but it cannot by itself prove that a
new unrecognized API was added as a boundary.

`graphInputDigest` already includes Java production source. Editing the source
therefore invalidates the graph. Focused positive and negative fixtures live in
`api/internal/contractscan/java_edges_test.go`; the positive fixture asserts
the exact source ID at the WebView sink.
