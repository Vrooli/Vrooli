package video

import "testing"

func TestDeblurRequestBoundsWork(t *testing.T) {
	for _, fps := range []int{0, 25} {
		if (DeblurRequest{FPS: fps}).Validate() == nil {
			t.Fatalf("accepted fps %d", fps)
		}
	}
	request := DeblurRequest{FPS: 24}
	if err := request.ValidateSource(Info{DurationMS: 4000, Width: 1280, Height: 720}); err != nil {
		t.Fatal(err)
	}
	for _, source := range []Info{
		{DurationMS: 4001, Width: 1280, Height: 720},
		{DurationMS: 1000, Width: 1282, Height: 720},
		{DurationMS: 1000, Width: 1000, Height: 1000},
	} {
		if request.ValidateSource(source) == nil {
			t.Fatalf("accepted source %+v", source)
		}
	}
}
