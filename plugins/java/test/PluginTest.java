import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.Collections;
import java.util.Date;
import java.util.HashSet;
import java.util.List;
import java.util.Set;
import java.util.UUID;
import java.util.concurrent.ConcurrentLinkedQueue;
import java.util.function.BooleanSupplier;
import java.util.logging.Handler;
import java.util.logging.LogRecord;
import net.trapcat.Trapcat;
import org.bukkit.BanEntry;
import org.bukkit.BanList;
import org.bukkit.Bukkit;
import org.bukkit.command.Command;
import org.bukkit.command.ConsoleCommandSender;
import org.bukkit.entity.Player;
import org.bukkit.event.player.AsyncPlayerPreLoginEvent;
import org.bukkit.event.player.PlayerJoinEvent;
import org.bukkit.event.player.PlayerQuitEvent;
import org.bukkit.plugin.Plugin;
import org.bukkit.plugin.java.JavaPlugin;
import org.bukkit.scheduler.BukkitScheduler;
import org.bukkit.scheduler.BukkitTask;

/**
 * Runs the plugin outside a game server, against a real Trapcat, which
 * java_test.go starts: PluginTest ADDRESS TOKEN. It stops and starts it with
 * "down" and "up" on the output, and gets a line back when that is done.
 */
public final class PluginTest {
    static final List<String> LOG = Collections.synchronizedList(new ArrayList<>());
    static final List<String> CHAT = Collections.synchronizedList(new ArrayList<>());
    static final List<String> KICKED = Collections.synchronizedList(new ArrayList<>());
    static final ConcurrentLinkedQueue<Runnable> MAIN = new ConcurrentLinkedQueue<>();
    static Thread mainThread;
    static Runnable everySecond;
    static long next;
    static Trapcat plugin;

    static final class Somebody implements Player {
        final String name, ip;
        final UUID id;
        final boolean admin;

        Somebody(String name, UUID id, String ip, boolean admin) {
            this.name = name;
            this.id = id;
            this.ip = ip;
            this.admin = admin;
        }

        public String getName() {
            return name;
        }

        public UUID getUniqueId() {
            return id;
        }

        public InetSocketAddress getAddress() {
            return new InetSocketAddress(address(ip), 50000);
        }

        public void kickPlayer(String why) {
            onlyMain();
            KICKED.add(name + ": " + why);
            leave(this);
        }

        public void sendMessage(String s) {
            CHAT.add(name + ": " + s);
        }

        public boolean hasPermission(String what) {
            return admin && what.startsWith("trapcat.command.tc");
        }
    }

    static final class Entry implements BanEntry<Object> {
        final String target, reason;
        final Date created = new Date(System.currentTimeMillis() / 1000 * 1000), ends;

        Entry(String target, String reason, Date ends) {
            this.target = target;
            this.reason = reason;
            this.ends = ends;
        }

        public String getTarget() {
            return target;
        }

        public Date getCreated() {
            return created;
        }

        public Date getExpiration() {
            return ends;
        }

        public String getReason() {
            return reason;
        }

        public String getSource() {
            return "Admin2";
        }
    }

    static final class Bans implements BanList<Object> {
        final Set<BanEntry> entries = new HashSet<>();

        public Set<BanEntry> getBanEntries() {
            onlyMain();
            return new HashSet<>(entries);
        }
    }

    static void onlyMain() {
        if (Thread.currentThread() != mainThread) {
            LOG.add("WRONG THREAD " + Thread.currentThread());
        }
    }

    static InetAddress address(String ip) {
        try {
            return InetAddress.getByName(ip);
        } catch (java.io.IOException e) {
            throw new IllegalStateException(e);
        }
    }

    /** run is the main thread of the server until something is true. */
    static boolean run(int seconds, BooleanSupplier until) {
        long stop = System.currentTimeMillis() + seconds * 1000L;
        while (System.currentTimeMillis() < stop) {
            for (Runnable r; (r = MAIN.poll()) != null; ) {
                r.run();
            }
            if (everySecond != null && System.currentTimeMillis() >= next) {
                next = System.currentTimeMillis() + 100; // ten times faster than a real server
                everySecond.run();
            }
            if (until.getAsBoolean()) {
                return true;
            }
            try {
                Thread.sleep(10);
            } catch (InterruptedException e) {
                return false;
            }
        }
        return until.getAsBoolean();
    }

    /** login returns why somebody may not get in, or null. */
    static String login(String name, UUID id, String ip) {
        AsyncPlayerPreLoginEvent e = new AsyncPlayerPreLoginEvent(name, address(ip), id);
        Thread t = new Thread(() -> plugin.onPreLogin(e));
        t.start();
        run(12, () -> !t.isAlive());
        if (t.isAlive()) {
            check(name + " does not wait forever", false);
        }
        return e.getLoginResult() == AsyncPlayerPreLoginEvent.Result.ALLOWED ? null : e.message;
    }

    static Somebody join(String name, UUID id, String ip, boolean admin) {
        String why = login(name, id, ip);
        check(name + " gets in", why == null);
        Somebody p = new Somebody(name, id, ip, admin);
        Bukkit.ONLINE.add(p);
        plugin.onJoin(new PlayerJoinEvent(p));
        return p;
    }

    static void leave(Player p) {
        if (Bukkit.ONLINE.remove(p)) {
            plugin.onQuit(new PlayerQuitEvent(p));
        }
    }

    static void type(Player p, String line) {
        String[] f = line.split(" ");
        plugin.onCommand(p, new Command(f[0]), f[0], java.util.Arrays.copyOfRange(f, 1, f.length));
    }

    static boolean has(List<String> list, String what) {
        synchronized (list) {
            return list.stream().anyMatch(s -> s.contains(what));
        }
    }

    static void check(String what, boolean ok) {
        if (!ok) {
            throw new AssertionError(what + "\nlog: " + LOG + "\nchat: " + CHAT + "\nkicked: " + KICKED);
        }
        System.out.println("ok " + what);
    }

    static void trapcat(String state) throws java.io.IOException {
        System.out.println(state);
        System.out.flush();
        while (System.in.read() != '\n') { }
    }

    public static void main(String[] args) throws Exception {
        mainThread = Thread.currentThread();
        Bukkit.scheduler = new BukkitScheduler() {
            public BukkitTask runTask(Plugin p, Runnable r) {
                MAIN.add(r);
                return null;
            }

            public BukkitTask runTaskTimer(Plugin p, Runnable r, long delay, long period) {
                everySecond = r;
                return null;
            }
        };
        JavaPlugin.LOG.setUseParentHandlers(false);
        JavaPlugin.LOG.addHandler(new Handler() {
            public void publish(LogRecord r) {
                LOG.add(r.getMessage() + (r.getThrown() == null ? "" : " " + r.getThrown()));
            }

            public void flush() { }

            public void close() { }
        });
        Bans names = new Bans(), ips = new Bans();
        Bukkit.BANS.put(BanList.Type.NAME, names);
        Bukkit.BANS.put(BanList.Type.IP, ips);
        JavaPlugin.CONFIG.values.put("address", args[0]);
        plugin = new Trapcat();
        plugin.enabled = true;
        plugin.onEnable();
        check("without a token it says so", has(LOG, "NOT RUNNING"));
        plugin.onDisable();

        UUID tom = UUID.randomUUID();
        Bukkit.ONLINE.add(new Somebody("Early", UUID.randomUUID(), "192.0.2.50", false));
        JavaPlugin.CONFIG.values.put("token", args[1]);
        plugin = new Trapcat();
        plugin.enabled = true;
        plugin.onEnable();
        check("it connects", run(5, () -> has(LOG, "Connected.")));

        Somebody boss = join("Boss", UUID.randomUUID(), "192.0.2.1", true);
        Somebody t = join("Tom", tom, "192.0.2.7", false);
        run(3, () -> false);
        type(t, "tcban Boss");
        check("only admins may use commands", run(5, () -> has(CHAT, "Tom: \u00a7a[Trapcat]\u00a7r You may not use this command.")));
        type(boss, "tcinfo Tom");
        check("an admin gets an answer", run(5, () -> has(CHAT, "192.0.2.7")));
        type(boss, "tc");
        check("the panel is in the chat", run(5, () -> has(CHAT, "1. Players online (")));
        type(boss, "tc 1");
        check("and takes a number", run(5, () -> has(CHAT, ". Tom (player ")));
        type(boss, "tcban Tom cheating \u00eb");
        check("a ban kicks", run(5, () -> has(KICKED, "Tom: ")));
        String why = login("Other", tom, "198.51.100.20");
        check("the same account stays out with a new IP and name: " + why,
                why != null && why.matches("You cannot join this server\\.\nTo appeal, give an admin this code: \\w+-\\w+"));

        Somebody eve = join("Eve", UUID.randomUUID(), "2001:db8:1:2::8", false);
        check("another plugin can ban", plugin.ban("eve", "spam", 7, "Admin1") && run(5, () -> has(KICKED, "Eve: You cannot join")));
        check("and it counts", run(5, () -> has(LOG, "Banned Eve")) && login("Eve2", eve.id, "198.51.100.21") != null);
        check("nobody is banned who was never there", !plugin.ban("Nobody", "x", 0, ""));

        Somebody max = join("Max", UUID.randomUUID(), "192.0.2.9", false);
        run(2, () -> false);
        Entry entry = new Entry("Max", "aimbot", new Date(System.currentTimeMillis() + 3600_000));
        names.entries.add(entry);
        leave(max);
        check("a ban of the server counts", run(5, () -> has(LOG, "Banned Max in Trapcat (aimbot).")) && login("Max2", max.id, "198.51.100.22") != null);
        ips.entries.add(new Entry("192.0.2.77", "bots", null));
        check("and one of an IP", run(15, () -> has(LOG, "Banned an IP")));
        names.entries.remove(entry);
        check("it says when the server lifts one", run(15, () -> has(LOG, "tcunban Max")));

        // Without accounts, anybody can use the name of somebody else.
        UUID offline = UUID.nameUUIDFromBytes("OfflinePlayer:Zoe".getBytes(StandardCharsets.UTF_8));
        names.entries.add(new Entry("Zoe", "x", null));
        check("a name without an account gets as far as the server", login("Zoe", offline, "192.0.2.90") == null);
        run(3, () -> false);
        check("but their IP is not banned for that name", !has(LOG, "Banned Zoe"));

        ConsoleCommandSender console = new ConsoleCommandSender() {
            public void sendMessage(String s) { }

            public boolean hasPermission(String s) {
                return true;
            }
        };
        plugin.onCommand(console, new Command("tcplayers"), "tcplayers", new String[0]);
        check("the console of the server works", run(5, () -> has(LOG, "Boss") && has(LOG, "Early")));

        run(12, () -> false); // the ban list is copied, at the latest now
        trapcat("down");
        check("it notices that Trapcat is down", run(5, () -> has(LOG, "NOT WORKING: no answer")));
        check("a banned IP stays out anyway", login("X", UUID.randomUUID(), "192.0.2.7") != null);
        check("also one that the server banned, and the network of an IPv6 address", login("Y", UUID.randomUUID(), "192.0.2.77") != null && login("X", UUID.randomUUID(), "2001:db8:1:2:ffff::1") != null);
        Somebody sly = join("Sly", tom, "198.51.100.23", false);
        Somebody bob = join("Bob", UUID.randomUUID(), "192.0.2.10", false);
        plugin.ban("Bob", "late", 0, "Admin1");
        int before = LOG.size();
        run(5, () -> false);
        check("the log is not flooded", LOG.size() == before);
        trapcat("up");
        check("a banned account is kicked when Trapcat is back", run(8, () -> has(KICKED, "Sly: You cannot join")));
        check("and the waiting ban is sent", run(5, () -> has(LOG, "Banned Bob")) && login("Bob2", bob.id, "198.51.100.24") != null);
        check("honest players stay", Bukkit.ONLINE.size() == 2);

        join("Last", UUID.randomUUID(), "192.0.2.11", false);
        plugin.ban("Last", "at the end", 0, "");
        plugin.enabled = false;
        plugin.onDisable();
        check("a ban right before the server stops is not lost", has(LOG, "Banned Last"));
        check("nothing went wrong", !has(LOG, "WRONG THREAD") && !has(LOG, "Please report"));
        System.out.println("everything works");
        System.exit(0);
    }
}
