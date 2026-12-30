// Part of a small stand-in for a game server, only for tests.
package org.bukkit;

public interface BanList<T> {
    enum Type { NAME, IP }

    java.util.Set<BanEntry> getBanEntries();
}
