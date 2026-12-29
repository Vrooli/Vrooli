package folders

import (
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
)

// ToProto and DescriptionFromProto carry a description inside a signed command.
func (d Description) ToProto() *channelv1.FolderDescription {
	return &channelv1.FolderDescription{
		PieceSize: d.PieceSize, Files: d.Files, Dirs: d.Dirs, Links: d.Links, Bytes: d.Bytes, RootMode: d.RootMode,
		ManifestBytes: d.ManifestBytes, ManifestSha256: d.ManifestSHA256, PiecesSha256: d.PiecesSHA256, Contents: d.Contents,
	}
}

func DescriptionFromProto(p *channelv1.FolderDescription) Description {
	return Description{
		PieceSize: p.GetPieceSize(), Files: p.GetFiles(), Dirs: p.GetDirs(), Links: p.GetLinks(), Bytes: p.GetBytes(), RootMode: p.GetRootMode(),
		ManifestBytes: p.GetManifestBytes(), ManifestSHA256: p.GetManifestSha256(), PiecesSHA256: p.GetPiecesSha256(), Contents: p.GetContents(),
	}
}
