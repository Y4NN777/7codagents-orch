package store

import (
	"errors"
	"math"
	"testing"
)

func TestNativeBudgetLedger(t *testing.T) {
	amount := int64(50)
	t1 := NativeTurn{NativeReservation: NativeReservation{Operation: "first", Model: "model", Assignment: "edit", Limit: 100, Reserve: 70}, RunID: "R", Host: "codex", Outcome: "exited", NativeResult: NativeResult{Cost: &amount}}
	t2 := NativeTurn{NativeReservation: NativeReservation{Operation: "second", Model: "model", Assignment: "edit", Limit: 100, Reserve: 40}, RunID: "S", Host: "codex", Outcome: "lost"}
	b, err := ProjectNativeBudget("M", []NativeTurn{t1, t2}, true)
	if err != nil || b.Estimated != 50 || b.Held != 40 || b.Remaining != 10 || len(b.Entries) != 2 {
		t.Fatal(b, err)
	}
	binding := b.Entries[0].Binding
	t1.Bill = &NativeBill{Amount: 90, Source: "first invoice"}
	b, err = ProjectNativeBudget("M", []NativeTurn{t1, t2}, true)
	if err != nil || b.Billed != 90 || b.Estimated != 0 || b.Held != 40 || b.Remaining != -30 || b.Entries[0].Binding != binding || *b.Entries[0].Observed != 50 {
		t.Fatal(b, err)
	}
	t2.Bill = &NativeBill{Amount: 0, Source: "second invoice"}
	b, err = ProjectNativeBudget("M", []NativeTurn{t1, t2}, false)
	if err != nil || b.Remaining != 10 || b.Held != 0 || len(b.Entries) != 0 {
		t.Fatal(b, err)
	}
	t2.Bill.Amount = math.MaxInt64
	if _, err = ProjectNativeBudget("M", []NativeTurn{t1, t2}, false); !errors.Is(err, ErrBudget) {
		t.Fatal("overflow", err)
	}
}
