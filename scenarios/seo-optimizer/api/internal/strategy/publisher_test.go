package strategy

import (
	"net/url"
	"testing"
	"time"
)

func TestInspectPublisher(t *testing.T) {
	source, _ := url.Parse("https://journal.example/story")
	target, _ := url.Parse("https://camp.example/lesson?q=1")
	raw := []byte(`<base href="https://camp.example/">
 <script>submit</script><template><a href="lesson?q=1">Hidden</a></template>
 <a hidden href="lesson?q=1">Invisible</a>
 <p>Submission guidelines</p>
 <article><a href="lesson?q=1#result" rel="nofollow ugc">Field trip</a></article>
 <footer><a href="lesson?q=2">Related</a></footer>
 <a href="https://camp.example.invalid/lesson?q=1">Similar</a>`)
	got, err := InspectPublisher(source, target, raw, time.Now())
	if err != nil || got.Exact != 1 || got.Coverage != 3 || got.Placement != "article" || got.OtherPages != 1 || got.Rel != "nofollow ugc" || len(got.SourceDigest) != 64 || len(got.Clues) != 3 {
		t.Fatal(got, err)
	}
}
func TestNoLostLinkClaims(t *testing.T) {
	source, _ := url.Parse("https://gazette.example/")
	target, _ := url.Parse("https://clubs.example/")
	got, err := InspectPublisher(source, target, []byte(`<a href="https://clubs.example/different">Paid listings</a>`), time.Now())
	if err != nil || got.Exact != 0 || got.Result != "Inconclusive" || len(got.Clues) != 2 {
		t.Fatal(got, err)
	}
	same, _ := url.Parse("https://www.clubs.example/about")
	if _, err = InspectPublisher(same, target, nil, time.Now()); err == nil {
		t.Fatal("same-site publisher accepted")
	}
}
