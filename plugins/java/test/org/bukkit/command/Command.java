// Part of a small stand-in for a game server, only for tests.
package org.bukkit.command;

public class Command {
    private final String name;

    public Command(String name) {
        this.name = name;
    }

    public String getName() {
        return name;
    }
}
