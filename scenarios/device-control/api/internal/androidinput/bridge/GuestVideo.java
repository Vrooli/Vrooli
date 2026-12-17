import android.content.Context;
import android.hardware.display.DisplayManager;
import android.hardware.display.VirtualDisplay;
import android.media.MediaCodec;
import android.media.MediaCodecInfo;
import android.media.MediaFormat;
import android.util.DisplayMetrics;
import android.view.Display;
import android.view.Surface;
import java.io.DataOutputStream;
import java.io.IOException;
import java.nio.ByteBuffer;

/**
 * One private, non-secure mirror per viewer of an SDK-owned guest. A codec
 * buffer has an exact length. Unlike a raw screenrecord byte stream, the
 * first still picture can be delivered before any input or screen motion.
 */
final class GuestVideo {
    private static final int MAX_PICTURE = 8 << 20;
    private static volatile boolean stopped;

    static void stream(Context context, GuestDisplay bridge) throws Exception {
        DisplayManager displays = context.getSystemService(DisplayManager.class);
        Display display = displays.getDisplay(Display.DEFAULT_DISPLAY);
        if (!bridge.awake(display)) return;
        DisplayMetrics metrics = new DisplayMetrics();
        display.getRealMetrics(metrics);
        int width = metrics.widthPixels, height = metrics.heightPixels;
        if (width < 2 || height < 2 || width > 1080 || height > 1080) return;
        int rotation = display.getRotation();
        // The host owns this exact process through its ADB pipe. Never
        // leave the projection running when that owner closes its viewer.
        new Thread(() -> {
            try { System.in.read(); } catch (IOException ignored) {}
            stopped = true;
        }).start();
        MediaCodec codec = MediaCodec.createEncoderByType(MediaFormat.MIMETYPE_VIDEO_AVC);
        Surface surface = null;
        VirtualDisplay projection = null;
        try {
            MediaFormat format = MediaFormat.createVideoFormat(MediaFormat.MIMETYPE_VIDEO_AVC, width, height);
            format.setInteger(MediaFormat.KEY_COLOR_FORMAT, MediaCodecInfo.CodecCapabilities.COLOR_FormatSurface);
            format.setInteger(MediaFormat.KEY_BIT_RATE, 3_000_000);
            format.setInteger(MediaFormat.KEY_FRAME_RATE, 30);
            format.setInteger(MediaFormat.KEY_I_FRAME_INTERVAL, 2);
            format.setInteger(MediaFormat.KEY_MAX_B_FRAMES, 0);
            format.setFloat(MediaFormat.KEY_MAX_FPS_TO_ENCODER, 30.0f);
            codec.configure(format, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE);
            surface = codec.createInputSurface();
            codec.start();
            projection = displays.createVirtualDisplay("Device Control", width, height, metrics.densityDpi,
                surface, DisplayManager.VIRTUAL_DISPLAY_FLAG_AUTO_MIRROR);
            if (projection == null || stopped) return;

            DataOutputStream out = new DataOutputStream(System.out);
            out.writeInt(0x41564331); // AVC1
            out.writeShort(width);
            out.writeShort(height);
            out.writeByte(rotation);
            MediaCodec.BufferInfo info = new MediaCodec.BufferInfo();
            byte[] config = new byte[0];
            while (!stopped) {
                int index = codec.dequeueOutputBuffer(info, 100_000L);
                if (index < 0) continue;
                if (info.size < 1 || info.size > MAX_PICTURE ||
                    (info.flags & MediaCodec.BUFFER_FLAG_PARTIAL_FRAME) != 0) break;
                ByteBuffer payload = codec.getOutputBuffer(index);
                byte[] frame = new byte[info.size];
                payload.get(frame);
                codec.releaseOutputBuffer(index, false);
                if ((info.flags & MediaCodec.BUFFER_FLAG_CODEC_CONFIG) != 0) {
                    if (frame.length > 65536) break;
                    config = frame;
                    continue;
                }
                boolean key = (info.flags & MediaCodec.BUFFER_FLAG_KEY_FRAME) != 0;
                int length = frame.length + (key ? config.length : 0);
                if (length > MAX_PICTURE || stopped) break;
                out.writeInt(key ? length | 0x80000000 : length);
                if (key) out.write(config);
                out.write(frame);
                out.flush();
                if (System.out.checkError()) break;
            }
        } finally {
            if (projection != null) projection.release();
            if (surface != null) surface.release();
            codec.release();
        }
    }
}
