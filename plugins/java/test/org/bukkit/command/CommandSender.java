// Part of a small stand-in for a game server, only for tests.
package org.bukkit.command;

public interface CommandSender {
    void sendMessage(String message);

    boolean hasPermission(String name);
}
