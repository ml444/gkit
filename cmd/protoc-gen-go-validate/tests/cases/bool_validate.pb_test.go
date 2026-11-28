package cases

import "testing"

func TestBooleanConstants(t *testing.T) {
	for _, value := range []bool{false, true} {
		for _, all := range []bool{false, true} {
			yes := &BoolConstTrue{Val: value}
			no := &BoolConstFalse{Val: value}
			yesErr, noErr := yes.Validate(), no.Validate()
			if all {
				yesErr, noErr = yes.ValidateAll(), no.ValidateAll()
			}
			if (yesErr != nil) == value {
				t.Fatalf("const true: value=%v all=%v err=%v", value, all, yesErr)
			}
			if (noErr != nil) != value {
				t.Fatalf("const false: value=%v all=%v err=%v", value, all, noErr)
			}
		}
	}
}
