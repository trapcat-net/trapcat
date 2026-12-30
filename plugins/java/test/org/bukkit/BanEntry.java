// Part of a small stand-in for a game server, only for tests.
package org.bukkit;

public interface BanEntry<T> {
    String getTarget();

    java.util.Date getCreated();

    java.util.Date getExpiration();

    String getReason();

    String getSource();
}
