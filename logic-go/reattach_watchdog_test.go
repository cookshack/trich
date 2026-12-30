package logic

import (
	"testing"
	"time"
)

func TestReattachTimeoutIsInactivityWatchdog(t *testing.T) {
	work := t.TempDir()
	svc, _ := newRestoreAuditService(t, work, "edit", "ctx-reattach-watchdog", "", nil)
	svc.extEvents = newExternalEventQueue()
	svc.reattachTimeout = 120 * time.Millisecond
	const adapterID = "buf-buf-test"

	svc.scheduleAdapterReattachTimeout(adapterID)
	// Progress spaced under the timeout but adding up to well over it must
	// keep the pending views alive without emitting a timeout event.
	for i := 0; i < 4; i++ {
		time.Sleep(60 * time.Millisecond)
		svc.touchAdapterReattachTimeout(adapterID)
		if evs := svc.extEvents.take(8); len(evs) != 0 {
			t.Fatalf("reattach timeout fired during progress: %+v", evs)
		}
	}
	// Once progress stops, silence for the timeout duration still settles to
	// the structured reattach timeout event.
	deadline := time.Now().Add(2 * time.Second)
	for {
		if evs := svc.extEvents.take(8); len(evs) > 0 {
			if len(evs) != 1 || evs[0].Type != "__reattach.timeout" ||
				evs[0].AdapterID != adapterID {
				t.Fatalf("silent reattach timeout mismatch: %+v", evs)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("reattach timeout did not fire after silence")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestReattachTimeoutProgressAfterRescheduleUsesCurrentWatchdog(t *testing.T) {
	work := t.TempDir()
	svc, _ := newRestoreAuditService(t, work, "edit", "ctx-reattach-reschedule", "", nil)
	svc.extEvents = newExternalEventQueue()
	svc.reattachTimeout = 100 * time.Millisecond
	const adapterID = "buf-buf-test"

	svc.scheduleAdapterReattachTimeout(adapterID)
	time.Sleep(50 * time.Millisecond)
	svc.scheduleAdapterReattachTimeout(adapterID)
	// The old watchdog must not fire early.
	time.Sleep(70 * time.Millisecond)
	if evs := svc.extEvents.take(8); len(evs) != 0 {
		t.Fatalf("stale reattach watchdog fired after reschedule: %+v", evs)
	}
	svc.touchAdapterReattachTimeout(adapterID)
	time.Sleep(70 * time.Millisecond)
	if evs := svc.extEvents.take(8); len(evs) != 0 {
		t.Fatalf("reattach timeout fired before reset deadline: %+v", evs)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if evs := svc.extEvents.take(8); len(evs) > 0 {
			if len(evs) != 1 || evs[0].Type != "__reattach.timeout" ||
				evs[0].AdapterID != adapterID {
				t.Fatalf("rescheduled reattach timeout mismatch: %+v", evs)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("rescheduled reattach timeout did not fire")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
