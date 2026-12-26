package main

import (
	"testing"

	"golang.org/x/sys/windows"
)

func TestProtectedClientDescriptor(t *testing.T) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sid := user.User.Sid.String()
	grant := "(A;;FA;;;" + sid + ")"
	children := "(A;OICI;FA;;;" + sid + ")"
	for _, tc := range []struct {
		name, dacl string
		directory  bool
		want       bool
	}{
		{"file", "P" + grant, false, true},
		{"file protected with auto-inheritance status", "PAI" + grant, false, true},
		{"directory", "P" + children, true, true},
		{"directory protected with auto-inheritance status", "PAI" + children, true, true},
		{"unprotected", "AI" + grant, false, false},
		{"pending inheritance", "PAR" + grant, false, false},
		{"inherited grant", "PAI(A;ID;FA;;;" + sid + ")", false, false},
		{"other user", "P(A;;FA;;;WD)", false, false},
		{"second grant", "P" + grant + "(A;;FR;;;WD)", false, false},
		{"deny", "P(D;;FA;;;" + sid + ")", false, false},
		{"read only", "P(A;;FR;;;" + sid + ")", false, false},
		{"directory without propagation", "P" + grant, true, false},
		{"file with child grant", "P" + children, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sa, err := security(tc.directory)
			if err != nil {
				t.Fatal(err)
			}
			for _, owner := range []string{sid, "WD"} {
				sd, err := windows.SecurityDescriptorFromString("O:" + owner + "D:" + tc.dacl)
				if err != nil {
					t.Fatal(err)
				}
				if ownerDescriptor(sd, sa.SecurityDescriptor) != (tc.want && owner == sid) {
					t.Fatalf("unexpected access decision, owner matches %v", owner == sid)
				}
			}
		})
	}
}
