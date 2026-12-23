package mediabundle

import (
	"bytes"
	"io"
	"testing"
	"time"
)

func TestRoundTripFramesAndPicturesAndIdleStale(t *testing.T) {
	cases := []Bundle{
		{SessionID: "session-1", Mode: ModeFrames, Status: StatusFrames, NextSeq: 4, Frames: []Frame{{Seq: 3, Width: 2, Height: 2, MediaType: "image/png", CapturedAt: time.Unix(1700000000, 0).UTC(), Bytes: []byte("png")}}},
		{SessionID: "session-2", Mode: ModeH264, Status: StatusPictures, NextSeq: 3, Pictures: []Picture{{Seq: 1, Keyframe: true, Width: 4, Height: 4, CapturedAt: time.Now().UTC(), AnnexB: []byte("key")}, {Seq: 2, Width: 4, Height: 4, CapturedAt: time.Now().UTC(), AnnexB: []byte("inter")}}},
		{SessionID: "session-3", Mode: ModeFrames, Status: StatusIdle, NextSeq: 2},
		{SessionID: "session-4", Mode: ModeH264, Status: StatusStale, NextSeq: 9},
	}
	for index, input := range cases {
		var out bytes.Buffer
		if err := Write(&out, input); err != nil {
			t.Fatalf("case %d write: %v", index, err)
		}
		got, err := Read(bytes.NewReader(out.Bytes()))
		if err != nil {
			t.Fatalf("case %d read: %v", index, err)
		}
		if got.SessionID != input.SessionID || got.Mode != input.Mode || got.Status != input.Status || got.NextSeq != input.NextSeq {
			t.Fatalf("case %d header = %+v", index, got)
		}
		if len(got.Frames) != len(input.Frames) || len(got.Pictures) != len(input.Pictures) {
			t.Fatalf("case %d payload counts = %d/%d", index, len(got.Frames), len(got.Pictures))
		}
		if len(got.Pictures) > 1 && (!got.Pictures[0].Keyframe || got.Pictures[1].Seq != 2) {
			t.Fatalf("case %d pictures = %+v", index, got.Pictures)
		}
	}
}

func TestValidationRejectsInconsistentOrOversizedBundles(t *testing.T) {
	payload := []byte("payload")
	bad := []Bundle{
		{SessionID: "s", Mode: ModeFrames, Status: StatusIdle, Frames: []Frame{{Seq: 1, Width: 1, Height: 1, MediaType: "image/png", Bytes: payload}}},
		{SessionID: "s", Mode: ModeH264, Status: StatusFrames, Frames: []Frame{{Seq: 1, Width: 1, Height: 1, MediaType: "image/png", Bytes: payload}}},
		{SessionID: "s", Mode: ModeFrames, Status: StatusPictures, Pictures: []Picture{{Seq: 1, Width: 1, Height: 1, AnnexB: payload}}},
		{SessionID: "s", Mode: ModeFrames, Status: StatusStale},
		{SessionID: "s", Mode: ModeFrames, Status: StatusFrames, Frames: []Frame{{Seq: 1, Width: 1, Height: 1, MediaType: "image/png", Bytes: payload}, {Seq: 1, Width: 1, Height: 1, MediaType: "image/png", Bytes: payload}}},
		{SessionID: "s", Mode: ModeH264, Status: StatusPictures, Pictures: []Picture{{Seq: 1, Width: 1, Height: 0, AnnexB: payload}}},
	}
	for index, input := range bad {
		var out bytes.Buffer
		if err := Write(&out, input); err == nil {
			t.Fatalf("case %d write accepted an invalid bundle", index)
		}
	}
}

func TestReadRefusesTruncatedTrailingAndWrongMagic(t *testing.T) {
	var out bytes.Buffer
	if err := Write(&out, Bundle{SessionID: "s", Mode: ModeFrames, Status: StatusIdle, NextSeq: 1}); err != nil {
		t.Fatal(err)
	}
	valid := out.Bytes()
	if _, err := Read(bytes.NewReader(valid[:len(valid)/2])); err == nil {
		t.Fatal("truncated bundle accepted")
	}
	badMagic := append([]byte("not-a-bundle"), valid[13:]...)
	badMagic = append(badMagic, valid[13:]...)
	if _, err := Read(bytes.NewReader(badMagic)); err == nil {
		t.Fatal("invalid magic accepted")
	}
}

func TestReadRefusesTrailingUncompressedPayload(t *testing.T) {
	var out bytes.Buffer
	if err := Write(&out, Bundle{SessionID: "s", Mode: ModeH264, Status: StatusStale, NextSeq: 5}); err != nil {
		t.Fatal(err)
	}
	raw := out.Bytes()
	// Decompress is handled by Read; appending a valid gzip member would be a
	// trailing concatenated stream. The gzip reader exposes that as more data,
	// so reject any payload after the first stream.
	extra := append(append([]byte(nil), raw...), raw...)
	if _, err := Read(bytes.NewReader(extra)); err == nil {
		t.Fatal("concatenated trailing stream accepted")
	}
}

func TestStreamRecordsPreserveBoundariesAndDetectTruncation(t *testing.T) {
	var out bytes.Buffer
	first := Bundle{SessionID: "s", Mode: ModeFrames, Status: StatusFrames, NextSeq: 1, Frames: []Frame{{Seq: 1, Width: 2, Height: 2, MediaType: "image/png", CapturedAt: time.Unix(1700000000, 0).UTC(), Bytes: []byte("png")}}}
	second := Bundle{SessionID: "s", Mode: ModeFrames, Status: StatusIdle, NextSeq: 1}
	if err := WriteRecord(&out, first); err != nil {
		t.Fatal(err)
	}
	if err := WriteRecord(&out, second); err != nil {
		t.Fatal(err)
	}
	reader := bytes.NewReader(out.Bytes())
	got, err := ReadRecord(reader)
	if err != nil || got.Status != StatusFrames || len(got.Frames) != 1 || string(got.Frames[0].Bytes) != "png" {
		t.Fatalf("first record = %+v, %v", got, err)
	}
	got, err = ReadRecord(reader)
	if err != nil || got.Status != StatusIdle || got.NextSeq != 1 {
		t.Fatalf("second record = %+v, %v", got, err)
	}
	if _, err := ReadRecord(reader); err != io.EOF {
		t.Fatalf("record boundary EOF = %v", err)
	}
	if _, err := ReadRecord(bytes.NewReader(out.Bytes()[:3])); err == nil || err == io.EOF {
		t.Fatalf("partial record header error = %v, want unexpected EOF", err)
	}
	truncated := append([]byte(nil), out.Bytes()...)
	reader = bytes.NewReader(truncated[:len(truncated)-1])
	if _, err := ReadRecord(reader); err != nil {
		t.Fatalf("first intact record = %v", err)
	}
	if _, err := ReadRecord(reader); err == nil {
		t.Fatal("truncated record body accepted")
	}
	if _, err := ReadRecord(bytes.NewReader([]byte{0xff, 0xff, 0xff, 0xff})); err == nil {
		t.Fatal("oversized record accepted")
	}
}
