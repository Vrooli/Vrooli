package com.vrooli.devicecontrol.capture;

import android.content.Context;
import android.graphics.ImageFormat;
import android.graphics.Point;
import android.hardware.display.DisplayManager;
import android.hardware.display.VirtualDisplay;
import android.media.Image;
import android.media.ImageReader;
import android.media.MediaCodec;
import android.media.MediaCodecInfo;
import android.media.MediaFormat;
import android.media.MediaMuxer;
import android.media.projection.MediaProjection;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.SystemClock;
import android.view.Display;

import java.io.File;
import java.nio.ByteBuffer;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicReference;

/** Records MediaProjection frames and counts delivered inputs against encoded outputs. */
final class ProjectedVideoRecorder {
    static final String COUNTER_SOURCE = "android-mediaprojection-image-reader-to-mediacodec";
    static final String COUNTER_SCOPE = "primary_video_encoder";
    private static final int MAX_IMAGES = 8;
    private static final int BIT_RATE = 4_000_000;
    private static final int FRAME_RATE = 30;

    static final class Result {
        final int width;
        final int height;
        final int sourceFrames;
        final int submittedFrames;
        final int encodedFrames;
        final int droppedFrames;
        final long firstFrameElapsedNanos;

        Result(int width, int height, int sourceFrames, int submittedFrames, int encodedFrames,
               int droppedFrames, long firstFrameElapsedNanos) {
            this.width = width;
            this.height = height;
            this.sourceFrames = sourceFrames;
            this.submittedFrames = submittedFrames;
            this.encodedFrames = encodedFrames;
            this.droppedFrames = droppedFrames;
            this.firstFrameElapsedNanos = firstFrameElapsedNanos;
        }
    }

    private final Context context;
    private final MediaProjection projection;
    private final File output;
    private final CountDownLatch started = new CountDownLatch(1);
    private final CountDownLatch stopped = new CountDownLatch(1);
    private final AtomicReference<Exception> failure = new AtomicReference<>();
    private HandlerThread thread;
    private Handler handler;
    private ImageReader reader;
    private VirtualDisplay display;
    private MediaCodec codec;
    private MediaMuxer muxer;
    private Result result;
    private int width;
    private int height;
    private final PrimaryFrameAccounting accounting = new PrimaryFrameAccounting();
    private int track = -1;
    private boolean muxerStarted;
    private boolean outputEnded;
    private long firstFrameElapsedNanos;
    private long firstImageTimestampNanos;
    private long lastQueuedPresentationUs;

    ProjectedVideoRecorder(Context context, MediaProjection projection, File output) {
        this.context = context.getApplicationContext();
        this.projection = projection;
        this.output = output;
    }

    void start() throws Exception {
        thread = new HandlerThread("device-control-projected-video");
        thread.start();
        handler = new Handler(thread.getLooper());
        handler.post(this::initialize);
        if (!started.await(10, TimeUnit.SECONDS)) {
            throw new IllegalStateException("Projected video recorder did not initialize within 10 seconds.");
        }
        Exception error = failure.get();
        if (error != null) {
            releaseResources();
            throw error;
        }
    }

    Result stop() throws Exception {
        if (handler == null || thread == null) {
            Exception startError = failure.get();
            if (startError != null) throw startError;
            throw new IllegalStateException("Projected video recorder was not started.");
        }
        if (!handler.post(this::finishOnCaptureThread)) throw new IllegalStateException("Projected video recorder thread is no longer accepting stop work.");
        if (!stopped.await(10, TimeUnit.SECONDS)) {
            throw new IllegalStateException("Projected video recorder did not finalize within 10 seconds.");
        }
        Exception error = failure.get();
        if (error != null) throw error;
        return result;
    }

    private void initialize() {
        try {
            Point size = displaySize();
            width = size.x & ~1;
            height = size.y & ~1;
            if (width < 2 || height < 2) throw new IllegalStateException("Android reported invalid display dimensions.");
            MediaFormat format = MediaFormat.createVideoFormat(MediaFormat.MIMETYPE_VIDEO_AVC, width, height);
            format.setInteger(MediaFormat.KEY_COLOR_FORMAT, MediaCodecInfo.CodecCapabilities.COLOR_FormatYUV420Flexible);
            format.setInteger(MediaFormat.KEY_BIT_RATE, BIT_RATE);
            format.setInteger(MediaFormat.KEY_FRAME_RATE, FRAME_RATE);
            format.setInteger(MediaFormat.KEY_I_FRAME_INTERVAL, 2);
            codec = MediaCodec.createEncoderByType(MediaFormat.MIMETYPE_VIDEO_AVC);
            codec.configure(format, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE);
            muxer = new MediaMuxer(output.getAbsolutePath(), MediaMuxer.OutputFormat.MUXER_OUTPUT_MPEG_4);
            reader = ImageReader.newInstance(width, height, ImageFormat.YUV_420_888, MAX_IMAGES);
            reader.setOnImageAvailableListener(this::consumeImages, handler);
            codec.start();
            display = projection.createVirtualDisplay("Device Control Capture", width, height,
                    context.getResources().getDisplayMetrics().densityDpi,
                    DisplayManager.VIRTUAL_DISPLAY_FLAG_AUTO_MIRROR, reader.getSurface(), null, handler);
            if (display == null) throw new IllegalStateException("Android did not create the projected video display.");
        } catch (Exception error) {
            fail(error);
            releaseResources();
        } finally {
            started.countDown();
        }
    }

    private Point displaySize() {
        DisplayManager manager = context.getSystemService(DisplayManager.class);
        Display current = manager == null ? null : manager.getDisplay(Display.DEFAULT_DISPLAY);
        if (current == null) throw new IllegalStateException("Android did not expose the default display.");
        Point size = new Point();
        current.getRealSize(size);
        return size;
    }

    private void consumeImages(ImageReader source) {
        try {
            Image image;
            while ((image = source.acquireNextImage()) != null) {
                try {
                    accounting.sourceFrameAcquired();
                    if (firstFrameElapsedNanos == 0) firstFrameElapsedNanos = SystemClock.elapsedRealtimeNanos();
                    encodeImage(image);
                } finally {
                    image.close();
                }
            }
            drainEncoder(false);
        } catch (Exception error) {
            fail(error);
        }
    }

    private void encodeImage(Image source) throws Exception {
        int inputIndex = codec.dequeueInputBuffer(0);
        if (inputIndex < 0) return; // This acquired source frame is counted as omitted.
        Image target = codec.getInputImage(inputIndex);
        if (target == null) {
            throw new IllegalStateException("Video encoder did not expose an image for its input buffer.");
        }
        try {
            Image.Plane[] sourcePlanes = source.getPlanes();
            Image.Plane[] targetPlanes = target.getPlanes();
            copyPlane(sourcePlanes[0], targetPlanes[0], width, height);
            copyPlane(sourcePlanes[1], targetPlanes[1], width / 2, height / 2);
            copyPlane(sourcePlanes[2], targetPlanes[2], width / 2, height / 2);
            long presentationUs = nextPresentationUs(source.getTimestamp());
            int inputSize = planeDataSize(targetPlanes[0], width, height)
                    + planeDataSize(targetPlanes[1], width / 2, height / 2)
                    + planeDataSize(targetPlanes[2], width / 2, height / 2);
            codec.queueInputBuffer(inputIndex, 0, inputSize, presentationUs, 0);
            accounting.encoderInputQueued();
        } catch (Exception error) {
            codec.queueInputBuffer(inputIndex, 0, 0, nextPresentationUs(source.getTimestamp()), MediaCodec.BUFFER_FLAG_CODEC_CONFIG);
            throw error;
        } finally {
            target.close();
        }
    }

    private long nextPresentationUs(long imageTimestampNanos) {
        if (firstImageTimestampNanos == 0) firstImageTimestampNanos = imageTimestampNanos;
        long value = Math.max(0, (imageTimestampNanos - firstImageTimestampNanos) / 1000);
        if (value <= lastQueuedPresentationUs && lastQueuedPresentationUs > 0) value = lastQueuedPresentationUs + 1;
        lastQueuedPresentationUs = value;
        return value;
    }

    private static void copyPlane(Image.Plane source, Image.Plane target, int planeWidth, int planeHeight) {
        ByteBuffer sourceBuffer = source.getBuffer().duplicate();
        ByteBuffer targetBuffer = target.getBuffer().duplicate();
        int sourceRowStride = source.getRowStride();
        int sourcePixelStride = source.getPixelStride();
        int targetRowStride = target.getRowStride();
        int targetPixelStride = target.getPixelStride();
        for (int row = 0; row < planeHeight; row++) {
            int sourceRow = row * sourceRowStride;
            int targetRow = row * targetRowStride;
            for (int column = 0; column < planeWidth; column++) {
                targetBuffer.put(targetRow + column * targetPixelStride,
                        sourceBuffer.get(sourceRow + column * sourcePixelStride));
            }
        }
    }

    private static int planeDataSize(Image.Plane plane, int planeWidth, int planeHeight) {
        return (planeHeight - 1) * plane.getRowStride() + (planeWidth - 1) * plane.getPixelStride() + 1;
    }

    private void finishOnCaptureThread() {
        try {
            if (display != null) {
                display.release();
                display = null;
            }
            if (reader != null) {
                reader.close();
                reader = null;
            }
            if (codec != null && !outputEnded) {
                int input = codec.dequeueInputBuffer(1_000);
                if (input >= 0) codec.queueInputBuffer(input, 0, 0, lastQueuedPresentationUs + 1, MediaCodec.BUFFER_FLAG_END_OF_STREAM);
                drainEncoder(true);
            }
            result = completedResult();
        } catch (Exception error) {
            fail(error);
        } finally {
            releaseResources();
            stopped.countDown();
        }
    }

    private Result completedResult() {
        PrimaryFrameAccounting.Snapshot counts = accounting.snapshot();
        if (counts.sourceFrames <= 0) throw new IllegalStateException("Projected video recording acquired no source frames.");
        return new Result(width, height, counts.sourceFrames, counts.submittedFrames, counts.encodedFrames,
                counts.droppedFrames, firstFrameElapsedNanos);
    }

    private void drainEncoder(boolean endOfStream) throws Exception {
        MediaCodec.BufferInfo info = new MediaCodec.BufferInfo();
        int idlePolls = 0;
        while (idlePolls < (endOfStream ? 40 : 1)) {
            int outputIndex = codec.dequeueOutputBuffer(info, endOfStream ? 10_000 : 0);
            if (outputIndex == MediaCodec.INFO_TRY_AGAIN_LATER) {
                idlePolls++;
                continue;
            }
            idlePolls = 0;
            if (outputIndex == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                if (muxerStarted) throw new IllegalStateException("Encoder output format changed more than once.");
                track = muxer.addTrack(codec.getOutputFormat());
                muxer.start();
                muxerStarted = true;
                continue;
            }
            if (outputIndex < 0) continue;
            ByteBuffer buffer = codec.getOutputBuffer(outputIndex);
            if ((info.flags & MediaCodec.BUFFER_FLAG_CODEC_CONFIG) == 0 && info.size > 0) {
                if (!muxerStarted || buffer == null) throw new IllegalStateException("Encoder produced a frame before its mux track started.");
                buffer.position(info.offset);
                buffer.limit(info.offset + info.size);
                muxer.writeSampleData(track, buffer, info);
                accounting.encoderOutputWritten();
            }
            if ((info.flags & MediaCodec.BUFFER_FLAG_END_OF_STREAM) != 0) outputEnded = true;
            codec.releaseOutputBuffer(outputIndex, false);
            if (outputEnded) break;
        }
        if (endOfStream && !outputEnded) throw new IllegalStateException("Video encoder did not finish output before the stop deadline.");
    }

    private void fail(Exception error) {
        failure.compareAndSet(null, error);
    }

    private void releaseResources() {
        if (display != null) {
            display.release();
            display = null;
        }
        if (reader != null) {
            reader.close();
            reader = null;
        }
        if (codec != null) {
            try { codec.stop(); } catch (RuntimeException ignored) { }
            codec.release();
            codec = null;
        }
        if (muxer != null) {
            if (muxerStarted) {
                try { muxer.stop(); } catch (RuntimeException ignored) { }
            }
            muxer.release();
            muxer = null;
        }
        if (thread != null) {
            thread.quitSafely();
            thread = null;
        }
    }
}
