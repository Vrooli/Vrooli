package com.vrooli.devicecontrol.capture;

import org.junit.Test;

import static org.junit.Assert.assertEquals;

public final class PrimaryFrameAccountingTest {
    @Test public void droppedFramesAreAcquiredSourceMinusEncodedOutput() {
        PrimaryFrameAccounting counts = new PrimaryFrameAccounting();
        for (int i = 0; i < 10; i++) counts.sourceFrameAcquired();
        for (int i = 0; i < 9; i++) counts.encoderInputQueued();
        for (int i = 0; i < 8; i++) counts.encoderOutputWritten();

        PrimaryFrameAccounting.Snapshot measured = counts.snapshot();
        assertEquals(10, measured.sourceFrames);
        assertEquals(9, measured.submittedFrames);
        assertEquals(8, measured.encodedFrames);
        assertEquals(2, measured.droppedFrames);
    }

    @Test(expected = IllegalStateException.class)
    public void rejectsOutputNotSubmittedToTheEncoder() {
        PrimaryFrameAccounting counts = new PrimaryFrameAccounting();
        counts.sourceFrameAcquired();
        counts.encoderOutputWritten();
        counts.snapshot();
    }
}
