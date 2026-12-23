package com.vrooli.devicecontrol.appdata;

import android.database.Cursor;
import android.database.sqlite.SQLiteDatabase;
import android.database.sqlite.SQLiteException;
import android.util.Base64;
import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.Locale;
import org.json.JSONArray;
import org.json.JSONObject;

/**
 * On-device SQLite authority for governed Device Control app-data writes.
 *
 * <p>Executed under the application's own UID through {@code run-as} and
 * {@code app_process}, so the write runs inside the application sandbox
 * against Android's own SQLite engine instead of a host snapshot copy. A
 * backup mode checkpoints the database and copies the complete pre-write
 * image; a write mode applies validated statements in one transaction,
 * verifies integrity before commit, checkpoints, and hashes the result.
 */
public final class SqliteHelper {
  private static String readAll(File file) throws Exception {
    FileInputStream in = new FileInputStream(file);
    try {
      ByteArrayOutputStream out = new ByteArrayOutputStream();
      byte[] buf = new byte[8192];
      int n;
      while ((n = in.read(buf)) > 0) out.write(buf, 0, n);
      return out.toString("UTF-8");
    } finally {
      in.close();
    }
  }

  private static void write(File file, String body) throws Exception {
    FileOutputStream out = new FileOutputStream(file);
    try {
      out.write(body.getBytes("UTF-8"));
    } finally {
      out.close();
    }
    file.setReadable(false, false);
    file.setReadable(true, true);
    file.setWritable(true, true);
  }

  private static void requireSQLiteFile(File file) throws Exception {
    FileInputStream in = new FileInputStream(file);
    try {
      byte[] header = new byte[16];
      int n = in.read(header);
      String expected = "SQLite format 3\u0000";
      if (n != 16 || !expected.equals(new String(header, StandardCharsets.US_ASCII))) {
        throw new IllegalArgumentException("file is not a database");
      }
    } finally {
      in.close();
    }
  }

  private static String hex(byte[] digest) {
    StringBuilder text = new StringBuilder(digest.length * 2);
    for (byte value : digest) text.append(String.format("%02x", value & 0xff));
    return text.toString();
  }

  private static String firstKeyword(String sql) {
    int i = 0;
    int length = sql.length();
    while (i < length) {
      while (i < length && Character.isWhitespace(sql.charAt(i))) i++;
      if (i + 1 < length && sql.charAt(i) == '-' && sql.charAt(i + 1) == '-') {
        i += 2;
        while (i < length && sql.charAt(i) != '\n') i++;
        continue;
      }
      if (i + 1 < length && sql.charAt(i) == '/' && sql.charAt(i + 1) == '*') {
        i += 2;
        while (i + 1 < length && !(sql.charAt(i) == '*' && sql.charAt(i + 1) == '/')) i++;
        i = Math.min(i + 2, length);
        continue;
      }
      break;
    }
    int start = i;
    while (i < length && Character.isLetter(sql.charAt(i))) i++;
    return sql.substring(start, i).toUpperCase(java.util.Locale.ROOT);
  }

  private static boolean isDML(String sql) {
    String keyword = firstKeyword(sql);
    return "INSERT".equals(keyword) || "UPDATE".equals(keyword)
        || "DELETE".equals(keyword) || "REPLACE".equals(keyword);
  }

  private static long changes(SQLiteDatabase db) {
    Cursor cursor = db.rawQuery("SELECT changes()", null);
    try {
      return cursor.moveToFirst() ? cursor.getLong(0) : 0;
    } finally {
      cursor.close();
    }
  }

  private static void checkpoint(SQLiteDatabase db) {
    Cursor cursor = db.rawQuery("PRAGMA wal_checkpoint(TRUNCATE)", null);
    try {
      if (cursor.moveToFirst() && cursor.getInt(0) != 0) {
        throw new IllegalStateException("WAL checkpoint is busy");
      }
    } finally {
      cursor.close();
    }
  }

  private static String integrity(SQLiteDatabase db) {
    Cursor cursor = db.rawQuery("PRAGMA integrity_check", null);
    try {
      String result = "ok";
      if (!cursor.moveToFirst()) return "no integrity_check result";
      do {
        String value = cursor.getString(0);
        if (value != null && !"ok".equalsIgnoreCase(value.trim())) {
          result = value.trim();
          break;
        }
      } while (cursor.moveToNext());
      return result;
    } finally {
      cursor.close();
    }
  }

  private static JSONObject copyWithDigest(File source, File destination) throws Exception {
    MessageDigest digest = MessageDigest.getInstance("SHA-256");
    long bytes = 0;
    FileInputStream in = new FileInputStream(source);
    FileOutputStream out = new FileOutputStream(destination);
    try {
      byte[] buf = new byte[64 * 1024];
      int n;
      while ((n = in.read(buf)) > 0) {
        out.write(buf, 0, n);
        digest.update(buf, 0, n);
        bytes += n;
      }
    } finally {
      try { in.close(); } finally { out.close(); }
    }
    destination.setReadable(false, false);
    destination.setReadable(true, true);
    destination.setWritable(true, true);
    JSONObject result = new JSONObject();
    result.put("bytes", bytes);
    result.put("sha256", hex(digest.digest()));
    return result;
  }

  private static JSONObject digestFile(File file) throws Exception {
    MessageDigest digest = MessageDigest.getInstance("SHA-256");
    long bytes = 0;
    FileInputStream in = new FileInputStream(file);
    try {
      byte[] buf = new byte[64 * 1024];
      int n;
      while ((n = in.read(buf)) > 0) {
        digest.update(buf, 0, n);
        bytes += n;
      }
    } finally {
      in.close();
    }
    JSONObject result = new JSONObject();
    result.put("bytes", bytes);
    result.put("sha256", hex(digest.digest()));
    return result;
  }

  private static JSONObject runBackup(File database, JSONObject request) throws Exception {
    requireSQLiteFile(database);
    String backupPath = request.getString("backup_path");
    File backup = new File(backupPath);
    File parent = database.getCanonicalFile().getParentFile();
    if (parent == null || !backup.getCanonicalPath().startsWith(parent.getCanonicalPath() + File.separator)) {
      throw new IllegalArgumentException("backup path must stay beside the database");
    }
    SQLiteDatabase db = SQLiteDatabase.openDatabase(database.getAbsolutePath(), null, SQLiteDatabase.OPEN_READWRITE);
    try {
      checkpoint(db);
    } finally {
      db.close();
    }
    JSONObject copy = copyWithDigest(database, backup);
    JSONObject result = new JSONObject();
    result.put("backup_bytes", copy.getLong("bytes"));
    result.put("backup_sha256", copy.getString("sha256"));
    return result;
  }

  private static String formatQueryFloat(double value) {
    if (!Double.isNaN(value) && !Double.isInfinite(value) && value == Math.rint(value) && Math.abs(value) < 1e15) {
      return Long.toString((long) value);
    }
    return Double.toString(value);
  }

  private static SQLiteDatabase openQueryDatabase(File database) {
    try {
      return SQLiteDatabase.openDatabase(database.getAbsolutePath(), null, SQLiteDatabase.OPEN_READONLY);
    } catch (SQLiteException readOnlyFailure) {
      String message = String.valueOf(readOnlyFailure.getMessage()).toLowerCase(Locale.ROOT);
      if (message.contains("not a database") || message.contains("malformed")) throw readOnlyFailure;
      // A WAL database without a live -shm cannot always be opened read-only.
      // Reopen read-write only so SQLite can recover WAL; this helper has no
      // mutating query path and only executes the validated SELECT/WITH through
      // rawQuery, so the connection never issues a write.
      return SQLiteDatabase.openDatabase(database.getAbsolutePath(), null, SQLiteDatabase.OPEN_READWRITE);
    }
  }

  private static JSONObject runQuery(File database, JSONObject request) throws Exception {
    requireSQLiteFile(database);
    String query = request.getString("query");
    String keyword = firstKeyword(query);
    if (!"SELECT".equals(keyword) && !"WITH".equals(keyword)) {
      throw new IllegalArgumentException("only SELECT or WITH queries are allowed");
    }
    int maxRows = request.getInt("max_rows");
    int maxBytes = request.getInt("max_bytes");
    if (maxRows <= 0 || maxRows > 200) throw new IllegalArgumentException("max_rows out of range");
    if (maxBytes <= 0 || maxBytes > 262144) throw new IllegalArgumentException("max_bytes out of range");
    SQLiteDatabase db = openQueryDatabase(database);
    try {
      Cursor cursor = db.rawQuery(query, null);
      try {
        String[] names = cursor.getColumnNames();
        JSONArray columns = new JSONArray();
        for (String name : names) columns.put(name);
        JSONArray rows = new JSONArray();
        int total = 0;
        boolean truncated = false;
        while (cursor.moveToNext()) {
          if (rows.length() >= maxRows) {
            truncated = true;
            break;
          }
          int rowSize = 16;
          JSONArray row = new JSONArray();
          for (int i = 0; i < names.length; i++) {
            Object normalized;
            int size;
            switch (cursor.getType(i)) {
              case Cursor.FIELD_TYPE_NULL:
                normalized = JSONObject.NULL;
                size = 0;
                break;
              case Cursor.FIELD_TYPE_INTEGER:
                long integer = cursor.getLong(i);
                normalized = integer;
                size = Long.toString(integer).length();
                break;
              case Cursor.FIELD_TYPE_FLOAT:
                double decimal = cursor.getDouble(i);
                normalized = decimal;
                size = formatQueryFloat(decimal).length();
                break;
              case Cursor.FIELD_TYPE_STRING:
                String text = cursor.getString(i);
                normalized = text == null ? JSONObject.NULL : text;
                size = text == null ? 0 : text.getBytes(StandardCharsets.UTF_8).length;
                break;
              case Cursor.FIELD_TYPE_BLOB:
                byte[] blob = cursor.getBlob(i);
                String encoded = blob == null ? "" : Base64.encodeToString(blob, Base64.NO_WRAP);
                normalized = encoded;
                size = encoded.length();
                break;
              default:
                String other = cursor.getString(i);
                normalized = other == null ? JSONObject.NULL : other;
                size = other == null ? 0 : other.getBytes(StandardCharsets.UTF_8).length;
                break;
            }
            row.put(normalized);
            rowSize += size + 16;
          }
          if (rowSize > maxBytes || total + rowSize > maxBytes) {
            if (rows.length() == 0) {
              JSONObject failure = new JSONObject();
              failure.put("error", "app-data query result exceeds the byte limit");
              failure.put("code", "query_too_large");
              return failure;
            }
            truncated = true;
            break;
          }
          rows.put(row);
          total += rowSize;
        }
        JSONObject result = new JSONObject();
        result.put("columns", columns);
        result.put("rows", rows);
        result.put("truncated", truncated);
        return result;
      } finally {
        cursor.close();
      }
    } finally {
      db.close();
    }
  }

  private static JSONObject runWrite(File database, JSONObject request) throws Exception {
    requireSQLiteFile(database);
    JSONArray statements = request.getJSONArray("statements");
    boolean hasExpected = request.has("expected_changes") && !request.isNull("expected_changes");
    long expected = hasExpected ? request.getLong("expected_changes") : -1;
    long rows = 0;
    String errorCode = null;
    String failureMessage = null;
    SQLiteDatabase db = SQLiteDatabase.openDatabase(database.getAbsolutePath(), null, SQLiteDatabase.OPEN_READWRITE);
    try {
      db.beginTransaction();
      try {
        for (int i = 0; i < statements.length(); i++) {
          String sql = statements.getString(i);
          db.execSQL(sql);
          if (isDML(sql)) rows += changes(db);
        }
        if (hasExpected && rows != expected) {
          errorCode = "unexpected_changes";
          failureMessage = "expected " + expected + " changed rows, got " + rows;
        } else {
          String check = integrity(db);
          if (!"ok".equalsIgnoreCase(check)) {
            errorCode = "integrity_failed";
            failureMessage = "SQLite integrity check failed: " + check;
          }
        }
        if (errorCode == null) db.setTransactionSuccessful();
      } finally {
        db.endTransaction();
      }
      if (errorCode == null) checkpoint(db);
    } finally {
      db.close();
    }
    if (errorCode != null) {
      JSONObject failure = new JSONObject();
      failure.put("error", failureMessage);
      failure.put("code", errorCode);
      failure.put("rows_affected", rows);
      return failure;
    }
    JSONObject written = digestFile(database);
    JSONObject result = new JSONObject();
    result.put("rows_affected", rows);
    result.put("integrity", "ok");
    result.put("verified", true);
    result.put("written_bytes", written.getLong("bytes"));
    result.put("written_sha256", written.getString("sha256"));
    return result;
  }

  public static void main(String[] args) {
    if (args.length != 2) {
      System.err.println("usage: SqliteHelper <database> <request.json>");
      System.exit(2);
    }
    File database = new File(args[0]);
    File requestFile = new File(args[1]);
    File responseFile = new File(args[1] + ".result");
    JSONObject response = new JSONObject();
    int exit = 0;
    try {
      JSONObject request = new JSONObject(readAll(requestFile));
      String mode = request.getString("mode");
      if ("backup".equals(mode)) {
        response = runBackup(database, request);
      } else if ("write".equals(mode)) {
        response = runWrite(database, request);
        if (response.has("error")) exit = 1;
      } else if ("query".equals(mode)) {
        response = runQuery(database, request);
        if (response.has("error")) exit = 1;
      } else {
        throw new IllegalArgumentException("unknown helper mode");
      }
    } catch (Throwable error) {
      exit = 1;
      try {
        String message = String.valueOf(error.getMessage());
        String lower = message.toLowerCase(Locale.ROOT);
        response = new JSONObject();
        response.put("error", message);
        response.put("code", lower.contains("not a database") || lower.contains("malformed") ? "not_sqlite" : "helper_failed");
      } catch (Throwable ignored) {}
      System.err.println("sqlite-helper: " + error);
    }
    try {
      write(responseFile, response.toString());
    } catch (Throwable error) {
      System.err.println("sqlite-helper: cannot write response: " + error);
      exit = 1;
    }
    System.exit(exit);
  }
}
