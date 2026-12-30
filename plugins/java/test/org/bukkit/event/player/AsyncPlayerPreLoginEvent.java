// Part of a small stand-in for a game server, only for tests.
package org.bukkit.event.player;

public class AsyncPlayerPreLoginEvent {
    public enum Result { ALLOWED, KICK_FULL, KICK_BANNED, KICK_WHITELIST, KICK_OTHER }

    private final String name;
    private final java.net.InetAddress address;
    private final java.util.UUID id;
    private Result result = Result.ALLOWED;
    public String message;

    public AsyncPlayerPreLoginEvent(String name, java.net.InetAddress address, java.util.UUID id) {
        this.name = name;
        this.address = address;
        this.id = id;
    }

    public String getName() {
        return name;
    }

    public java.net.InetAddress getAddress() {
        return address;
    }

    public java.util.UUID getUniqueId() {
        return id;
    }

    public Result getLoginResult() {
        return result;
    }

    public void disallow(Result result, String message) {
        this.result = result;
        this.message = message;
    }
}
