package com.vrooli.devicecontrol.capture;

/** Counts one producer input boundary against the same encoder's final output. */
final class PrimaryFrameAccounting {
    private int sourceFrames;
    private int submittedFrames;
    private int encodedFrames;

    synchronized void sourceFrameAcquired() {
        sourceFrames++;
    }

    synchronized void encoderInputQueued() {
        submittedFrames++;
    }

    synchronized void encoderOutputWritten() {
        encodedFrames++;
    }

    synchronized Snapshot snapshot() {
        if (sourceFrames < 0 || submittedFrames < 0 || encodedFrames < 0 || submittedFrames > sourceFrames || encodedFrames > submittedFrames) {
            throw new IllegalStateException("Primary frame counters are inconsistent.");
        }
        return new Snapshot(sourceFrames, submittedFrames, encodedFrames, sourceFrames - encodedFrames);
    }

    static final class Snapshot {
        final int sourceFrames;
        final int submittedFrames;
        final int encodedFrames;
        final int droppedFrames;

        Snapshot(int sourceFrames, int submittedFrames, int encodedFrames, int droppedFrames) {
            this.sourceFrames = sourceFrames;
            this.submittedFrames = submittedFrames;
            this.encodedFrames = encodedFrames;
            this.droppedFrames = droppedFrames;
        }
    }
}
