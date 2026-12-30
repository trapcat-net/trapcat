package net.trapcat;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.Proxy;
import java.net.URL;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;
import java.util.logging.Logger;

/** Client talks to Trapcat. All methods wait for the answer, so never call them on the main thread. */
final class Client {
    private static final int TIME = 5000; // ms to wait at most

    /** Answer has status 0 if there was none. */
    static final class Answer {
        final int status;
        final String text;

        Answer(int status, String text) {
            this.status = status;
            this.text = text;
        }

        boolean ok() {
            return status >= 200 && status < 300;
        }
    }

    private final String address, base, token;
    private final Logger log;
    private Boolean working; // null until the first answer

    Client(String address, String token, Logger log) {
        this.address = address;
        this.base = address.contains("://") ? address : "http://" + address;
        this.token = token;
        this.log = log;
    }

    /** post sends a form: name, value, name, value... */
    Answer post(String path, Object... fields) {
        StringBuilder body = new StringBuilder("token=").append(encode(token));
        for (int i = 0; i < fields.length; i += 2) {
            body.append('&').append(fields[i]).append('=').append(encode(String.valueOf(fields[i + 1])));
        }
        return send(path, "application/x-www-form-urlencoded", body.toString());
    }

    /** command carries out a command with all rights, as the console of the server has them. */
    String command(String line) {
        Answer a = send("/v1/commands", "application/json", "{\"command\":" + quote(line) + "}");
        String text = a.ok() ? field(a.text, "text") : null;
        return text != null ? text : "Trapcat does not answer (" + a.status + ").";
    }

    private Answer send(String path, String type, String body) {
        Answer a;
        HttpURLConnection c = null;
        try {
            c = (HttpURLConnection) new URL(base + path).openConnection(Proxy.NO_PROXY);
            c.setConnectTimeout(TIME);
            c.setReadTimeout(TIME);
            c.setInstanceFollowRedirects(false);
            c.setRequestMethod("POST");
            c.setDoOutput(true);
            c.setRequestProperty("Content-Type", type);
            if (type.endsWith("json")) {
                c.setRequestProperty("Authorization", "Bearer " + token);
            }
            try (OutputStream out = c.getOutputStream()) {
                out.write(body.getBytes(StandardCharsets.UTF_8));
            }
            int status = c.getResponseCode();
            try (InputStream in = status < 400 ? c.getInputStream() : c.getErrorStream()) {
                a = new Answer(status, read(in));
            }
        } catch (IOException | RuntimeException e) {
            if (c != null) {
                c.disconnect();
            }
            a = new Answer(0, "");
        }
        note(a);
        return a;
    }

    /** note writes to the log when Trapcat stops or starts to answer. */
    private synchronized void note(Answer a) {
        if (a.status == 409) {
            return; // the ban list changed in between
        }
        if (working == null || working != a.ok()) {
            if (a.ok()) {
                log.info("Connected.");
            } else if (a.status == 0) {
                log.warning("NOT WORKING: no answer from Trapcat at " + address + ". Is it running?");
            } else if (a.status == 401) {
                log.warning("NOT WORKING: the token is wrong. Copy it from the Trapcat config to plugins/Trapcat/config.yml.");
            } else {
                log.warning("NOT WORKING: Trapcat answered " + a.status + " " + a.text.trim());
            }
        }
        working = a.ok();
    }

    private static String read(InputStream in) throws IOException {
        if (in == null) {
            return "";
        }
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        byte[] part = new byte[8192];
        for (int n; (n = in.read(part)) > 0; ) {
            out.write(part, 0, n);
        }
        return new String(out.toByteArray(), StandardCharsets.UTF_8);
    }

    private static String encode(String s) {
        try {
            return URLEncoder.encode(s, "UTF-8");
        } catch (IOException e) {
            throw new IllegalStateException(e); // UTF-8 always exists
        }
    }

    static String quote(String s) {
        StringBuilder out = new StringBuilder("\"");
        for (char c : s.toCharArray()) {
            if (c == '"' || c == '\\') {
                out.append('\\').append(c);
            } else if (c < ' ') {
                out.append(String.format("\\u%04x", (int) c));
            } else {
                out.append(c);
            }
        }
        return out.append('"').toString();
    }

    /** field returns a text from a flat JSON object, or null. */
    static String field(String json, String name) {
        int i = json.indexOf("\"" + name + "\":");
        i = i < 0 ? -1 : json.indexOf('"', i + name.length() + 3);
        if (i < 0) {
            return null;
        }
        StringBuilder out = new StringBuilder();
        for (i++; i < json.length() && json.charAt(i) != '"'; i++) {
            char c = json.charAt(i);
            if (c != '\\' || i + 1 >= json.length()) {
                out.append(c);
                continue;
            }
            c = json.charAt(++i);
            if (c == 'u' && i + 4 < json.length()) {
                out.append((char) Integer.parseInt(json.substring(i + 1, i + 5), 16));
                i += 4;
            } else {
                int k = "nrtbf".indexOf(c);
                out.append(k < 0 ? c : "\n\r\t\b\f".charAt(k));
            }
        }
        return out.toString();
    }
}
