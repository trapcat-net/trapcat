// Part of a small stand-in for a game server, only for tests.
package org.bukkit.entity;

public interface Player extends org.bukkit.command.CommandSender {
    String getName();

    java.util.UUID getUniqueId();

    java.net.InetSocketAddress getAddress();

    void kickPlayer(String message);
}
