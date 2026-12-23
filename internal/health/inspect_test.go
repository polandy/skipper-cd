package health

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestInspect_NoIDsRunsNothing(t *testing.T) {
	out := dockerHost(healthyIn("/srv/app", "web"))

	got, err := Inspect(context.Background(), out, nil)

	if got != nil || err != nil || len(out.calls) != 0 {
		t.Errorf("got %v, %v after calls %v; want nil, nil and no call", got, err, out.calls)
	}
}

func TestInspect_ExactArgv(t *testing.T) {
	out := dockerHost(healthyIn("/srv/b", "web"), healthyIn("/srv/a", "db"))

	got, err := Inspect(context.Background(), out, []string{"/srv/b/web", "/srv/a/db"})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := [][]string{append(append([]string{"docker"}, inspectArgs...), "/srv/b/web", "/srv/a/db")}
	if !reflect.DeepEqual(out.calls, want) {
		t.Errorf("calls = %v, want %v", out.calls, want)
	}
	containers := []Container{{Service: "db", Name: "db", State: "running"}, {Service: "web", Name: "web", State: "running"}}
	if !reflect.DeepEqual(got, containers) {
		t.Errorf("got %+v\nwant %+v", got, containers)
	}
}

func TestInspect_FailureWithoutOutputIsTheError(t *testing.T) {
	failure := errors.New("daemon gone")
	out := &fakeOutputter{fn: func([]string) ([]byte, error) { return []byte("\n"), failure }}

	got, err := Inspect(context.Background(), out, []string{"a"})

	if got != nil || !errors.Is(err, failure) {
		t.Errorf("got %v, %v; want nil and %v", got, err, failure)
	}
}

func TestInspect_FailureWithPartialOutputIsParsed(t *testing.T) {
	out := &fakeOutputter{fn: func([]string) ([]byte, error) {
		return []byte("a\t/srv/app\tweb\t/web\trunning\t\t0\t\t\t\t0\t0\t\n"), errors.New("no such container: b")
	}}

	got, err := Inspect(context.Background(), out, []string{"a", "b"})

	want := []Container{{Service: "web", Name: "web", State: "running"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
}
