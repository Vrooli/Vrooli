import java.io.BufferedInputStream;
import java.io.PrintWriter;
import java.lang.reflect.Method;
import java.util.Base64;

/**
 * A bounded stdin protocol around the device's own shell input implementation.
 * This process has no listener: the owning ADB shell is its only input channel.
 */
public final class InputBridge {
    private static String readLine(BufferedInputStream in) throws Exception {
        StringBuilder line = new StringBuilder();
        for (;;) {
            int value = in.read();
            if (value == -1) return line.length() == 0 ? null : "";
            if (value == '\n') return line.toString();
            if (value < 32 || value > 126 || line.length() >= 255) return "";
            line.append((char)value);
        }
    }

    private static boolean number(String value, int maximum) {
        if (!value.matches("[0-9]{1,5}")) return false;
        return Integer.parseInt(value) <= maximum;
    }

    private static String[] command(String[] fields) {
        if (fields.length == 3 && fields[1].equals("K") && fields[2].matches("KEYCODE_[A-Z0-9_]{1,56}")) {
            return new String[]{"keyevent", fields[2]};
        }
        if (fields.length == 4 && fields[1].equals("T") && number(fields[2], 16383) && number(fields[3], 16383)) {
            return new String[]{"tap", fields[2], fields[3]};
        }
        if (fields.length == 7 && fields[1].equals("S") && number(fields[2], 16383) && number(fields[3], 16383)
                && number(fields[4], 16383) && number(fields[5], 16383) && number(fields[6], 10000)) {
            return new String[]{"swipe", fields[2], fields[3], fields[4], fields[5], fields[6]};
        }
        if (fields.length == 3 && fields[1].equals("X") && fields[2].matches("[A-Za-z0-9+/=]{1,1400}")) {
            try {
                byte[] bytes = Base64.getDecoder().decode(fields[2]);
                if (bytes.length == 0 || bytes.length > 1024) return null;
                for (byte value : bytes) {
                    if (value == 0) return null;
                }
                return new String[]{"text", new String(bytes, java.nio.charset.StandardCharsets.UTF_8)};
            } catch (IllegalArgumentException error) {
                return null;
            }
        }
        return null;
    }

    public static void main(String[] args) throws Exception {
        Method input = Class.forName("com.android.commands.input.Input").getMethod("main", String[].class);
        Method keyCode = Class.forName("android.view.KeyEvent").getMethod("keyCodeFromString", String.class);
        BufferedInputStream in = new BufferedInputStream(System.in);
        PrintWriter out = new PrintWriter(System.out, true);
        out.println("READY 1");
        String line;
        while ((line = readLine(in)) != null) {
            String[] fields = line.split(" ", -1);
            if (fields.length == 1 && fields[0].equals("QUIT")) break;
            if (fields.length == 0 || !fields[0].matches("[1-9][0-9]{0,9}")) break;
            String[] command = command(fields);
            if (command == null) { out.println("ERR " + fields[0]); continue; }
            try {
                if (fields[1].equals("K") && ((Integer)keyCode.invoke(null, fields[2])).intValue() == 0) {
                    out.println("ERR " + fields[0]);
                    continue;
                }
                input.invoke(null, (Object)command);
                out.println("OK " + fields[0]);
            } catch (Throwable e) {
                out.println("ERR " + fields[0]);
                break;
            }
        }
    }
}
