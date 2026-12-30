// Part of a small stand-in for a game server, only for tests.
package org.bukkit.event.player;

public abstract class PlayerEvent {
    private final org.bukkit.entity.Player player;

    PlayerEvent(org.bukkit.entity.Player player) {
        this.player = player;
    }

    public final org.bukkit.entity.Player getPlayer() {
        return player;
    }
}
