// Part of a small stand-in for a game server, only for tests.
package org.bukkit.plugin;

public interface PluginManager {
    void registerEvents(org.bukkit.event.Listener listener, Plugin plugin);
}
