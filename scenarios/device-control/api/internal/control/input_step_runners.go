package control

import (
	"context"

	"device-control/strategy"
)

type stepDispatch func(context.Context, strategy.Actuation) error

func runTapStep(ctx context.Context, dispatch stepDispatch, step Step) error {
	x, y, err := coordinates(step)
	if err != nil {
		return err
	}
	return dispatch(ctx, strategy.Actuation{Pointer: &strategy.PointerEvent{Kind: "tap", X: x, Y: y, Normalized: !pixelStep(step)}})
}

func runKeyStep(ctx context.Context, dispatch stepDispatch, step Step) error {
	return dispatch(ctx, strategy.Actuation{Key: &strategy.KeyEvent{Kind: "press", Key: step.Target}})
}

func runSwipeStep(ctx context.Context, dispatch stepDispatch, step Step) error {
	return executeGesture(ctx, dispatch, step)
}

func runLongPressStep(ctx context.Context, dispatch stepDispatch, step Step) error {
	return executeGesture(ctx, dispatch, step)
}

func runDoubleTapStep(ctx context.Context, dispatch stepDispatch, step Step) error {
	return executeGesture(ctx, dispatch, step)
}

func runDragStep(ctx context.Context, dispatch stepDispatch, step Step) error {
	return executeGesture(ctx, dispatch, step)
}

func runFlingStep(ctx context.Context, dispatch stepDispatch, step Step) error {
	return executeGesture(ctx, dispatch, step)
}

func runPinchStep(ctx context.Context, dispatch stepDispatch, step Step) error {
	return executePinch(ctx, dispatch, step)
}

func runScrollToStep(ctx context.Context, dispatch stepDispatch, step Step) error {
	return executeScrollTo(ctx, dispatch, step)
}

func runTextStep(ctx context.Context, dispatch stepDispatch, step Step) error {
	return dispatch(ctx, strategy.Actuation{Text: step.Target})
}
