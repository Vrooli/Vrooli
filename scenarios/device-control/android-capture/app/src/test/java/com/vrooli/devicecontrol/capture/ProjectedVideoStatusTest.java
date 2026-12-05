package com.vrooli.devicecontrol.capture;

import org.json.JSONObject;
import org.junit.Test;

import java.io.File;
import java.nio.file.Files;

import static org.junit.Assert.assertEquals;

public final class ProjectedVideoStatusTest {
    @Test public void statusPersistsPairedPrimaryVideoCounters() throws Exception {
        File directory = Files.createTempDirectory("projected-video-status-").toFile();
        ProjectedVideoRecorder.Result result = new ProjectedVideoRecorder.Result(
                1080, 1920, 90, 89, 87, 3, 123456789L);
        File statusFile = new File(directory, "status.json");
        try {
            CaptureService.writeStatus(directory, "stopped", "finalized", 100L, 110L, 7, -30.5, result);
            JSONObject status = new JSONObject(new String(Files.readAllBytes(statusFile.toPath()), java.nio.charset.StandardCharsets.UTF_8));

            assertEquals(1080, status.getInt("video_width"));
            assertEquals(1920, status.getInt("video_height"));
            assertEquals(90, status.getInt("source_frames"));
            assertEquals(89, status.getInt("submitted_frames"));
            assertEquals(87, status.getInt("encoded_frames"));
            assertEquals(3, status.getInt("dropped_frames"));
            assertEquals(ProjectedVideoRecorder.COUNTER_SOURCE, status.getString("primary_drop_counter_source"));
            assertEquals(ProjectedVideoRecorder.COUNTER_SCOPE, status.getString("primary_drop_counter_scope"));
        } finally {
            Files.deleteIfExists(statusFile.toPath());
            Files.deleteIfExists(directory.toPath());
        }
    }
}
