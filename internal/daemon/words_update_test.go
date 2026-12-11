package daemon

import (
	"fmt"
	"testing"

	"github.com/Shuushi0/AutoDPI/internal/update"
)

// What stopped an update is shown in the reader's language.
func TestUpdateErrorsInTurkish(t *testing.T) {
	for _, err := range []error{
		fmt.Errorf("%w: x", update.ErrVerify), fmt.Errorf("%w: ciadpi", update.ErrSelfTest),
		fmt.Errorf("%w: x", update.ErrGone), fmt.Errorf("%w: x", update.ErrHalfSwapped),
	} {
		if got := worded(err.Error(), true); got == err.Error() {
			t.Errorf("not put into Turkish: %q", got)
		}
		if got := worded(err.Error(), false); got != err.Error() {
			t.Errorf("English changed: %q", got)
		}
	}
}
