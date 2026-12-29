// Package folders carries a whole folder from one computer to another.
//
// The folder is described by a manifest: every file, directory and link in a
// fixed order, with each file's own hash. The contents, joined in that order,
// are cut into equal pieces that each have a hash. Many small files share a
// piece and a large file spans many, so both move at the same speed, and a
// dropped connection costs at most the pieces that were on their way.
//
// The receiver collects pieces in a stage beside the final place, reads every
// file back from disk, and only then renames the stage into place. Until that
// rename nothing is visible at the destination.
//
// Memory holds a few pieces and an index of the manifest. Disk holds one copy
// at each end and no copy in between.
//
// The package knows nothing about who may send what. Callers decide that, and
// authenticate the description before a Receiver is given it.
package folders
