package views

import "testing"

func TestTreeName(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"logout.manual.yaml", "logout"},
		{"login_with_email.manual.yaml", "login with email"},
		{"exactly_twenty_chars.manual.yaml", "exactly twenty chars"},
		{"reset_password_with_expired_link.manual.yaml", "reset password with..."},
		{"notes.yaml", "notes.yaml"},
		{"čeština_s_diakritikou_dlouhá.manual.yaml", "čeština s diakritiko..."},
	} {
		if got := truncate(treeName(tt.in), treeNameMax); got != tt.want {
			t.Errorf("%q: got %q, want %q", tt.in, got, tt.want)
		}
	}
}
