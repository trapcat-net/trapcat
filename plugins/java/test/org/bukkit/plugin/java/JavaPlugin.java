// Part of a small stand-in for a game server, only for tests.
package org.bukkit.plugin.java;

public abstract class JavaPlugin implements org.bukkit.plugin.Plugin {
    public static final java.util.logging.Logger LOG = java.util.logging.Logger.getAnonymousLogger();
    public static final org.bukkit.configuration.file.FileConfiguration CONFIG = new org.bukkit.configuration.file.FileConfiguration();
    public boolean enabled;

    public void onEnable() { }

    public void onDisable() { }

    public final boolean isEnabled() {
        return enabled;
    }

    public void saveDefaultConfig() { }

    public org.bukkit.configuration.file.FileConfiguration getConfig() {
        return CONFIG;
    }

    public java.util.logging.Logger getLogger() {
        return LOG;
    }

    public boolean onCommand(org.bukkit.command.CommandSender sender, org.bukkit.command.Command command, String label, String[] args) {
        return false;
    }
}
