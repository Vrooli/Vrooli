package main

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestShutdownDBMWorkersDrainBeforeClosingDB(t *testing.T) {
	firstErr := errors.New("worker did not drain")
	secondErr := errors.New("executor did not drain")
	var got []string
	steps := []shutdownStep{
		{name: "worker", run: func(context.Context) error {
			got = append(got, "worker")
			return firstErr
		}},
		{name: "executor", run: func(context.Context) error {
			got = append(got, "executor")
			return secondErr
		}},
		{name: "later executor", run: func(context.Context) error {
			got = append(got, "later executor")
			return nil
		}},
	}

	err := shutdownDBMWorkers(context.Background(), steps, func() error {
		got = append(got, "db")
		return nil
	})

	if !errors.Is(err, firstErr) || !errors.Is(err, secondErr) {
		t.Fatalf("shutdown error = %v, want both drain errors", err)
	}
	if want := []string{"worker", "executor", "later executor"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("shutdown order = %v, want %v (DB close must be skipped)", got, want)
	}
}

func TestShutdownDBMWorkersClosesDBAfterSuccessfulDrain(t *testing.T) {
	var got []string
	steps := []shutdownStep{
		{name: "worker", run: func(context.Context) error {
			got = append(got, "worker")
			return nil
		}},
		{name: "executor", run: func(context.Context) error {
			got = append(got, "executor")
			return nil
		}},
	}

	err := shutdownDBMWorkers(context.Background(), steps, func() error {
		got = append(got, "db")
		return nil
	})
	if err != nil {
		t.Fatalf("shutdown error = %v, want nil", err)
	}
	if want := []string{"worker", "executor", "db"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("shutdown order = %v, want %v", got, want)
	}
}
