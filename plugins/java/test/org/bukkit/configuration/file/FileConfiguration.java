// Part of a small stand-in for a game server, only for tests.
package org.bukkit.configuration.file;

public class FileConfiguration {
    public final java.util.Map<String, Object> values = new java.util.HashMap<>();

    public String getString(String name, String or) {
        return (String) values.getOrDefault(name, or);
    }

    public boolean getBoolean(String name, boolean or) {
        return (Boolean) values.getOrDefault(name, or);
    }
}
