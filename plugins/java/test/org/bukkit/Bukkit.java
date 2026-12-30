// Part of a small stand-in for a game server, only for tests.
package org.bukkit;

public final class Bukkit {
    public static final java.util.Map<BanList.Type, BanList<?>> BANS = new java.util.HashMap<>();
    public static final java.util.List<org.bukkit.entity.Player> ONLINE = new java.util.ArrayList<>();
    public static org.bukkit.scheduler.BukkitScheduler scheduler;

    public static java.util.Collection<? extends org.bukkit.entity.Player> getOnlinePlayers() {
        return ONLINE;
    }

    public static org.bukkit.entity.Player getPlayer(java.util.UUID id) {
        for (org.bukkit.entity.Player p : ONLINE) {
            if (p.getUniqueId().equals(id)) {
                return p;
            }
        }
        return null;
    }

    @SuppressWarnings("unchecked")
    public static <T extends BanList<?>> T getBanList(BanList.Type type) {
        return (T) BANS.get(type);
    }

    public static org.bukkit.scheduler.BukkitScheduler getScheduler() {
        return scheduler;
    }

    public static org.bukkit.plugin.PluginManager getPluginManager() {
        return (listener, plugin) -> { };
    }
}
