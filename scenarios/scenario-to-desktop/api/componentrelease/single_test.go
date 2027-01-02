package componentrelease

import (
	list "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	"testing"
)

func TestSingleAppPlanCannotConcealBatchChanges(t *testing.T) {
	bird := &list.ListedApp{Id: "bird", Packages: []*list.AppPackage{{Sha256: "hash"}}}
	other := &list.ListedApp{Id: "other"}
	before := &list.AppList{Apps: []*list.ListedApp{bird}}
	after := &list.AppList{Withdrawn: []*list.WithdrawnApp{{Id: "bird"}}}
	if c := singleAppChange(before, after); c == nil || !c.Withdrawn || c.Packages[0].Sha256 != "hash" {
		t.Fatal(c)
	}
	if c := singleAppChange(after, before); c == nil || c.Withdrawn || c.AppId != "bird" {
		t.Fatal(c)
	}
	after.Apps = []*list.ListedApp{other}
	if c := singleAppChange(before, after); c != nil {
		t.Fatal(c)
	}
	after.Apps = nil
	after.Withdrawn = append(after.Withdrawn, &list.WithdrawnApp{Id: "other"})
	if c := singleAppChange(before, after); c != nil {
		t.Fatal(c)
	}
}
