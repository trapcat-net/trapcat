package net.trapcat;

import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.UnknownHostException;
import java.util.ArrayList;
import java.util.Collections;
import java.util.Date;
import java.util.HashMap;
import java.util.HashSet;
import java.util.Iterator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.UUID;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.Executors;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.TimeUnit;
import java.util.logging.Level;
import org.bukkit.BanEntry;
import org.bukkit.BanList;
import org.bukkit.Bukkit;
import org.bukkit.command.Command;
import org.bukkit.command.CommandSender;
import org.bukkit.command.ConsoleCommandSender;
import org.bukkit.entity.Player;
import org.bukkit.event.EventHandler;
import org.bukkit.event.EventPriority;
import org.bukkit.event.Listener;
import org.bukkit.event.player.AsyncPlayerPreLoginEvent;
import org.bukkit.event.player.PlayerJoinEvent;
import org.bukkit.event.player.PlayerQuitEvent;
import org.bukkit.plugin.java.JavaPlugin;

/**
 * Trapcat for game servers with plugins in Java. Asks Trapcat about every
 * player before they get in. The settings are in config.yml, see README.md.
 */
public final class Trapcat extends JavaPlugin implements Listener {
    private static final int MAX_BANS = 100; // waiting for Trapcat to be back
    private static final int MAX_SEEN = 1000;
    private static final int MAX_ID = 100000; // that Trapcat accepts
    private static final int LIST_TIME = 10; // seconds between two looks at the ban list
    private static final int FOLLOW_TIME = 10; // the same for the bans of the game server

    /** Somebody who is on the server, or was. */
    private static final class Person {
        final String name, ip, account;
        final UUID uuid;
        int id, serial;
        volatile boolean sent; // Trapcat knows that they are here
        volatile boolean checked; // Trapcat let them in

        Person(String name, UUID uuid, InetAddress ip) {
            this.name = name;
            this.uuid = uuid;
            this.ip = ip.getHostAddress().replaceAll("%.*", "");
            // Without a check by the game's makers, the UUID is made from the
            // name. Anybody could use the one of somebody else.
            this.account = uuid.version() == 3 ? "" : uuid.toString();
        }
    }

    private static final class Ban {
        final String name, ip, account, reason, admin;
        final long seconds; // 0 = forever

        Ban(String name, String ip, String account, String reason, long seconds, String admin) {
            this.name = name;
            this.ip = ip;
            this.account = account;
            this.reason = reason == null ? "" : reason;
            this.seconds = seconds;
            this.admin = admin == null ? "" : admin;
        }
    }

    private Client client;
    private String service, message, appeal;
    private boolean strict, follow;
    private ScheduledExecutorService worker;
    private long started;

    private final Map<UUID, Person> online = new ConcurrentHashMap<>();
    private final Map<Integer, Person> gone = new ConcurrentHashMap<>(); // Trapcat still has to hear it
    private int serials;
    // By name in small letters: who can be recognized when the server bans
    // them, and from which IP somebody was let in.
    private final Map<String, Person> seen = newest(MAX_SEEN);
    private final Map<String, String> passed = newest(MAX_SEEN);

    private volatile Map<String, Long> bans = Collections.emptyMap(); // a copy, for when Trapcat is down
    private String bansVersion = "";
    private volatile String session = "";
    private final List<Ban> waiting = new ArrayList<>(); // bans that Trapcat does not have yet
    private final Object sending = new Object();
    private final Map<String, Object[]> followed = new HashMap<>(); // bans of the game server: name, end
    private int ticks, listed = LIST_TIME;
    private boolean look;

    private static <V> Map<String, V> newest(final int max) {
        return Collections.synchronizedMap(new LinkedHashMap<String, V>() {
            private static final long serialVersionUID = 1L;

            @Override
            protected boolean removeEldestEntry(Map.Entry<String, V> eldest) {
                return size() > max;
            }
        });
    }

    private static String key(String name) {
        return name.toLowerCase(Locale.ROOT);
    }

    @Override
    public void onEnable() {
        saveDefaultConfig();
        String token = getConfig().getString("token", "");
        if (token.isEmpty()) {
            getLogger().warning("NOT RUNNING: there is no token in plugins/Trapcat/config.yml. Copy it from the Trapcat config, then restart the server.");
            return;
        }
        client = new Client(getConfig().getString("address", "127.0.0.1:8787"), token, getLogger());
        service = getConfig().getString("service", "");
        message = colors(getConfig().getString("message", "You cannot join this server."));
        appeal = colors(getConfig().getString("appeal", "To appeal, give an admin this code:"));
        strict = getConfig().getBoolean("strict", false);
        follow = getConfig().getBoolean("follow-bans", true);
        started = System.currentTimeMillis();
        for (Player p : Bukkit.getOnlinePlayers()) {
            add(p);
        }
        worker = Executors.newScheduledThreadPool(2, r -> {
            Thread t = new Thread(r, "Trapcat");
            t.setDaemon(true);
            return t;
        });
        worker.scheduleWithFixedDelay(() -> quietly(this::round), 0, 1, TimeUnit.SECONDS);
        Bukkit.getPluginManager().registerEvents(this, this);
        if (follow) {
            Bukkit.getScheduler().runTaskTimer(this, this::followBans, 20, 20);
        }
    }

    @Override
    public void onDisable() {
        if (worker == null) {
            return;
        }
        worker.shutdown();
        sendBans(); // after a restart nobody would remember them
    }

    private static String colors(String s) {
        return s == null ? "" : s.replaceAll("&([0-9a-fk-orA-FK-OR])", "\u00a7$1");
    }

    /** quietly keeps an error in one round from ending all later ones. */
    private void quietly(Runnable r) {
        try {
            r.run();
        } catch (RuntimeException e) {
            getLogger().log(Level.WARNING, "Please report this: https://github.com/trapcat-net/trapcat/issues", e);
        }
    }

    private void later(Runnable r) {
        try {
            worker.execute(() -> quietly(r));
        } catch (RejectedExecutionException e) {
            // The server is stopping.
        }
    }

    /** onMain runs something that only the main thread of the server may do. */
    private void onMain(Runnable r) {
        if (isEnabled()) {
            Bukkit.getScheduler().runTask(this, r);
        }
    }

    // Who may get in.

    private static final class Verdict {
        final String refused; // what to tell a player who must stay out, or null
        final boolean answered;

        Verdict(String refused, boolean answered) {
            this.refused = refused;
            this.answered = answered;
        }
    }

    private Verdict judge(Person p) {
        Client.Answer a = client.post("/v1/simple/connection", "ip", p.ip, "service", service, "name", p.name, "client_id", p.account);
        String[] f = a.text.trim().split(" ", 3);
        if (!a.ok() || f.length < 2) {
            if (inCopy(p.ip)) {
                return new Verdict(message, false);
            }
            return new Verdict(strict ? "The ban check does not work at the moment. Try again later." : null, false);
        }
        if (!f[0].equals("block")) {
            return new Verdict(null, true);
        }
        String rest = f.length > 2 ? f[2] : "";
        if (rest.startsWith("wait ")) {
            long minutes = (Long.parseLong(rest.substring(5)) + 59) / 60;
            return new Verdict("You can join again in " + minutes + (minutes == 1 ? " minute." : " minutes."), true);
        }
        return new Verdict(rest.isEmpty() || appeal.isEmpty() ? message : message + "\n" + appeal + " " + rest, true);
    }

    /** onPreLogin runs outside the main thread, so it may wait. */
    @EventHandler(priority = EventPriority.NORMAL)
    public void onPreLogin(AsyncPlayerPreLoginEvent e) {
        if (e.getLoginResult() != AsyncPlayerPreLoginEvent.Result.ALLOWED) {
            return;
        }
        quietly(() -> {
            Person p = new Person(e.getName(), e.getUniqueId(), e.getAddress());
            Verdict v = judge(p);
            if (v.refused != null) {
                getLogger().info(p.name + " was refused.");
                e.disallow(AsyncPlayerPreLoginEvent.Result.KICK_OTHER, v.refused);
                return;
            }
            if (v.answered) {
                passed.put(key(p.name), p.ip);
            }
            if (!p.account.isEmpty()) {
                seen.put(key(p.name), p); // if the server refuses them now, their IP is known
            }
        });
    }

    @EventHandler(priority = EventPriority.MONITOR)
    public void onJoin(PlayerJoinEvent e) {
        add(e.getPlayer());
    }

    /** add runs on the main thread, like remove. */
    private void add(Player player) {
        InetSocketAddress a = player.getAddress();
        if (a == null || a.getAddress() == null) {
            return;
        }
        Person p = new Person(player.getName(), player.getUniqueId(), a.getAddress());
        p.checked = p.ip.equals(passed.remove(key(p.name)));
        remove(p.uuid);
        Set<Integer> used = new HashSet<>(gone.keySet());
        for (Person o : online.values()) {
            used.add(o.id);
        }
        do {
            p.id = ++serials % MAX_ID;
        } while (used.contains(p.id));
        p.serial = serials;
        seen.put(key(p.name), p);
        online.put(p.uuid, p);
    }

    @EventHandler(priority = EventPriority.MONITOR)
    public void onQuit(PlayerQuitEvent e) {
        remove(e.getPlayer().getUniqueId());
        look = true; // perhaps they were banned
    }

    private void remove(UUID uuid) {
        Person p = online.remove(uuid);
        if (p != null) {
            gone.put(p.id, p);
        }
    }

    private void kick(Person p, String why) {
        onMain(() -> {
            Player player = Bukkit.getPlayer(p.uuid);
            if (player != null && online.get(p.uuid) == p) {
                player.kickPlayer(why);
            }
        });
    }

    // What happens every second, outside the main thread.

    private void round() {
        sync();
        sendBans();
        if (++listed >= LIST_TIME) {
            listed = 0;
            copyBans();
        }
    }

    /** sync tells Trapcat who is on the server, so that commands find them, and gets who must be kicked. */
    private void sync() {
        StringBuilder lines = new StringBuilder();
        List<Person> left = new ArrayList<>(gone.values());
        left = left.subList(0, Math.min(left.size(), 1000));
        for (Person p : left) {
            lines.append(p.id).append('\n');
        }
        List<Person> news = new ArrayList<>();
        for (Person p : online.values()) {
            if (!p.sent && news.size() < 100) {
                lines.append(p.id).append('\t').append(p.serial).append('\t').append(p.ip).append('\t')
                        .append(p.account).append('\t').append(p.name).append('\n');
                news.add(p);
            }
        }
        Client.Answer a = client.post("/v1/simple/sync", "service", service, "session", session, "players", lines, "utf8", 1);
        if (!a.ok()) {
            return;
        }
        String[] answer = a.text.trim().split("\r?\n");
        if (!answer[0].equals(session)) { // Trapcat was restarted and knows nobody
            session = answer[0];
            gone.clear();
            for (Person p : online.values()) {
                p.sent = false;
            }
            return;
        }
        for (Person p : news) {
            p.sent = true;
        }
        for (Person p : left) {
            gone.remove(p.id, p);
        }
        for (int i = 1; i < answer.length; i++) {
            String[] f = answer[i].split(" ", 3);
            for (Person p : online.values()) {
                if (f.length == 3 && f[0].equals(String.valueOf(p.id)) && f[1].equals(String.valueOf(p.serial))) {
                    kick(p, f[2]);
                }
            }
        }
        recheck();
    }

    /** recheck asks about those who got in while Trapcat was down, or before this plugin was started. */
    private void recheck() {
        for (Person p : online.values()) {
            if (p.checked) {
                continue;
            }
            Verdict v = judge(p);
            if (!v.answered) {
                return;
            }
            p.checked = true;
            if (v.refused != null) {
                kick(p, v.refused);
            }
        }
    }

    // The copy of the ban list.

    private void copyBans() {
        Map<String, Long> copy = new HashMap<>();
        String version = bansVersion;
        for (int offset = 0; ; ) {
            Client.Answer a = client.post("/v1/simple/bans", "version", version, "offset", offset, "limit", 1000);
            if (!a.ok() || a.text.trim().equals("same")) {
                return; // on 409 the next round starts again
            }
            String[] lines = a.text.trim().split("\r?\n");
            String[] head = lines[0].split(" ");
            for (int i = 1; i < lines.length; i++) {
                String[] f = lines[i].split(" ");
                copy.put(network(f[0].replaceAll("/.*", "")), Long.parseLong(f[1]));
            }
            version = head[0];
            offset = Integer.parseInt(head[1]);
            if (offset == 0) {
                break;
            }
        }
        bans = copy;
        bansVersion = version;
    }

    /** network returns the first half of an IPv6 address, which is what a ban covers. */
    static String network(String ip) {
        if (!ip.matches("[0-9a-fA-F:.]*:[0-9a-fA-F:.]*")) {
            return ip;
        }
        try {
            byte[] b = InetAddress.getByName(ip).getAddress(); // an address, so nothing is looked up
            StringBuilder out = new StringBuilder();
            for (int i = 0; i < 8 && b.length == 16; i++) {
                out.append(String.format("%02x", b[i]));
            }
            return b.length == 16 ? out + "/64" : InetAddress.getByAddress(b).getHostAddress();
        } catch (UnknownHostException e) {
            return ip;
        }
    }

    private boolean inCopy(String ip) {
        Long ends = bans.get(network(ip));
        return ends != null && (ends == 0 || ends > System.currentTimeMillis() / 1000);
    }

    // Bans.

    private void add(Ban ban) {
        synchronized (waiting) {
            if (waiting.size() >= MAX_BANS) {
                waiting.remove(0);
            }
            waiting.add(ban);
        }
    }

    /** sendBans sends the waiting bans, the oldest first. */
    private void sendBans() {
        synchronized (sending) {
            while (true) {
                Ban b;
                synchronized (waiting) {
                    if (waiting.isEmpty()) {
                        return;
                    }
                    b = waiting.get(0);
                }
                Client.Answer a = client.post("/v1/simple/ban", "ip", b.ip, "name", b.name, "client_id", b.account,
                        "reason", b.reason, "duration_seconds", b.seconds, "banned_by", b.admin);
                if (a.status == 0 || a.status == 401 || a.status >= 500) {
                    return; // again later
                }
                synchronized (waiting) {
                    waiting.remove(b);
                }
                if (a.ok()) {
                    getLogger().info("Banned " + (b.name.isEmpty() ? "an IP" : b.name) + " in Trapcat (" + b.reason + ").");
                }
            }
        }
    }

    /**
     * ban is for the ban command of another plugin. It also kicks. Call it on
     * the main thread.
     *
     * @param name somebody who is on the server or was there since it started
     * @param days 0 for forever
     * @return false if the player is not known
     */
    public boolean ban(String name, String reason, double days, String admin) {
        Person p = seen.get(key(name));
        if (p == null || worker == null) {
            return false;
        }
        add(new Ban(p.name, p.ip, p.account, reason, Math.round(days * 86400), admin));
        later(this::sendBans);
        Person here = online.get(p.uuid);
        if (here != null) {
            kick(here, message);
        }
        return true;
    }

    /** followBans finds bans that were made with /ban and /ban-ip of the game server. */
    private void followBans() {
        if (++ticks < FOLLOW_TIME && !look) {
            return;
        }
        ticks = 0;
        look = false;
        long now = System.currentTimeMillis();
        Set<String> there = new HashSet<>();
        int before = waiting();
        for (Object o : Bukkit.getBanList(BanList.Type.NAME).getBanEntries()) {
            BanEntry<?> e = (BanEntry<?>) o;
            if (e.getTarget() != null) {
                follow(e, false, seen.get(key(e.getTarget())), now, there);
            }
        }
        for (Object o : Bukkit.getBanList(BanList.Type.IP).getBanEntries()) {
            BanEntry<?> e = (BanEntry<?>) o;
            // The server keeps whole seconds. Older ones are not new to anybody.
            if (e.getTarget() != null && e.getCreated() != null && e.getCreated().getTime() >= started - 1000) {
                follow(e, true, null, now, there);
            }
        }
        for (Iterator<Map.Entry<String, Object[]>> i = followed.entrySet().iterator(); i.hasNext(); ) {
            Map.Entry<String, Object[]> f = i.next();
            if (there.contains(f.getKey())) {
                continue;
            }
            i.remove();
            Date ends = (Date) f.getValue()[1];
            if (ends == null || ends.getTime() > now) {
                getLogger().info("The ban of " + f.getValue()[0] + " was lifted or changed on the server. To lift it in Trapcat too: tcunban " + f.getValue()[0]);
            }
        }
        if (waiting() > before) {
            later(this::sendBans);
        }
    }

    private int waiting() {
        synchronized (waiting) {
            return waiting.size();
        }
    }

    /** follow takes over one ban. p is null for the ban of an IP, or if the player is not known. */
    private void follow(BanEntry<?> e, boolean isIP, Person p, long now, Set<String> there) {
        Date ends = e.getExpiration();
        if (ends != null && ends.getTime() <= now) {
            return;
        }
        String who = e.getTarget(), id = key(who) + " " + (e.getCreated() == null ? 0 : e.getCreated().getTime());
        there.add(id);
        if (followed.containsKey(id) || p == null && !isIP) {
            return;
        }
        followed.put(id, new Object[] {who, ends});
        long seconds = ends == null ? 0 : (ends.getTime() - now + 999) / 1000;
        add(p == null ? new Ban("", who, "", e.getReason(), seconds, e.getSource())
                : new Ban(p.name, p.ip, p.account, e.getReason(), seconds, e.getSource()));
    }

    // Commands.

    @Override
    public boolean onCommand(CommandSender sender, Command command, String label, String[] args) {
        if (worker == null) {
            sender.sendMessage("Trapcat is not running. The log of the server says why.");
            return true;
        }
        String line = (command.getName() + " " + String.join(" ", args)).trim();
        if (sender instanceof ConsoleCommandSender) { // it needs no rights
            later(() -> {
                for (String s : client.command(line).split("\r?\n")) {
                    getLogger().info(s);
                }
            });
            return true;
        }
        Person p = sender instanceof Player ? online.get(((Player) sender).getUniqueId()) : null;
        if (p == null) {
            sender.sendMessage("Only players and the console can use this.");
            return true;
        }
        int admin = sender.hasPermission("trapcat.command." + command.getName()) ? 1 : 0;
        later(() -> {
            Client.Answer a = client.post("/v1/simple/command", "session", session, "player", p.id, "serial", p.serial,
                    "admin", admin, "command", line, "utf8", 1);
            String text = a.ok() ? a.text.trim() : "Trapcat does not answer.";
            onMain(() -> {
                for (String s : text.split("\r?\n")) {
                    sender.sendMessage("\u00a7a[Trapcat]\u00a7r " + s);
                }
            });
        });
        return true;
    }
}
