/*
 * Trapcat for game servers with AMX Mod X: stops banned players from coming back.
 * https://github.com/trapcat-net/trapcat, AGPL-3.0. See README.md in this folder.
 * The settings are in configs/trapcat.ini. Needs AMX Mod X 1.9 or newer.
 */

#include <amxmodx>
#include <amxmisc>
#include <sockets>

#pragma semicolon 1
#pragma dynamic 32768

#define SLOTS 8			// requests at the same time
#define SEND 4096
#define RECEIVE 6144
#define PAGE 100		// bans per request
#define TIMEOUT 2.5		// seconds
#define LIST_TIME 10		// seconds between two looks at the ban list
#define MAX_BANS 32		// waiting for Trapcat to be back
#define BAN_LENGTH 700

// What a request is about.
enum { FREE, CHECK, SYNC, LIST, BAN, COMMAND, CONSOLE };

// What Trapcat said about a player.
enum { NOBODY, UNCHECKED, ASKING, CHECKED };

new const COMMANDS[][] = { "tcban", "tctban", "tckick", "tccd", "tcunban", "tcinfo", "tcplayers", "tchelp" };

new g_host[64], g_port, g_token[385], g_auth[129], g_service[193];
new g_message[128], g_appeal[96], bool:g_accounts;
new bool:g_ready, g_working = -1;	// -1 until the first answer

new g_kind[SLOTS], g_socket[SLOTS], g_who[SLOTS], g_userid[SLOTS], bool:g_sent[SLOTS], Float:g_until[SLOTS];
new g_out[SLOTS][SEND], g_in[SLOTS][RECEIVE], g_length[SLOTS];

new g_state[33], bool:g_told[33], bool:g_listed[33], bool:g_chat[33];
new Trie:g_seen;			// by userid, account and IP: IP, account and name
new g_log[160], g_logged;		// the log of AMX Mod X, and how much of it was read
new g_session[32], bool:g_syncing;

new Trie:g_bans, Trie:g_copy, g_version[48], g_copyVersion[48], bool:g_listing, g_listed_at;
new Array:g_waiting, bool:g_banning;

public plugin_init()
{
	register_plugin("Trapcat", "20", "trapcat-net");
	g_seen = TrieCreate();
	g_bans = TrieCreate();
	g_copy = TrieCreate();
	g_waiting = ArrayCreate(BAN_LENGTH);
	for (new i = 0; i < sizeof COMMANDS; i++) register_concmd(COMMANDS[i], "onCommand", -1, "- Trapcat, see tchelp");
	register_clcmd("say", "onSay");
	register_clcmd("say_team", "onSay");
}

public plugin_cfg()
{
	new path[160], line[256], bool:known = true, accounts[8] = "auto";
	get_configsdir(path, charsmax(path));
	add(path, charsmax(path), "/trapcat.ini");
	g_message = "You cannot join this server.";
	g_appeal = "To appeal, give an admin this code:";
	new address[64], token[129], service[65], file = fopen(path, "rt");
	while (file && fgets(file, line, charsmax(line)))
	{
		new name[16], value[192];
		trim(line);
		if (!line[0] || line[0] == '#' || line[0] == ';') continue;
		strtok2(line, name, charsmax(name), value, charsmax(value), '=');
		trim(name);
		trim(value);
		if (equal(name, "address")) copy(address, charsmax(address), value);
		else if (equal(name, "token")) copy(token, charsmax(token), value);
		else if (equal(name, "service")) copy(service, charsmax(service), value);
		else if (equal(name, "message")) copy(g_message, charsmax(g_message), value);
		else if (equal(name, "appeal")) copy(g_appeal, charsmax(g_appeal), value);
		else if (equal(name, "accounts")) copy(accounts, charsmax(accounts), value);
		else known = false;
		if (!known)
		{
			log_amx("There is no setting %s in trapcat.ini.", name);
			known = true;
		}
	}
	if (file) fclose(file);
	if (!token[0])
	{
		log_amx("NOT RUNNING: there is no token in configs/trapcat.ini.");
		return;
	}
	new port[8];
	strtok2(address, g_host, charsmax(g_host), port, charsmax(port), ':');
	g_port = str_to_num(port);
	if (!is_ip(g_host) || !g_port)
	{
		log_amx("NOT RUNNING: address in configs/trapcat.ini must be an IP and a port, like 127.0.0.1:8787.");
		return;
	}
	copy(g_auth, charsmax(g_auth), token);
	encode(g_token, charsmax(g_token), token);
	encode(g_service, charsmax(g_service), service);
	// Programs that let in players without a real account make up the
	// account, or believe what the player says it is.
	g_accounts = equal(accounts, "1") || (!equal(accounts, "0") && !cvar_exists("dp_version") && !cvar_exists("reu_version"));
	if (!g_accounts) log_amx("Accounts are not used, because players can choose them on this server. See README.md.");
	g_ready = true;
	loadWaiting();
	followLog(true);
	set_task(0.1, "poll", .flags = "b");
	set_task(1.0, "tick", .flags = "b");
}

public plugin_end()
{
	for (new i = 0; i < SLOTS; i++) if (g_kind[i] != FREE) socket_close(g_socket[i]);
	if (g_ready) saveWaiting();
}

// ------------------------------------------------------------------ players

public client_connect(id)
{
	g_state[id] = is_user_bot(id) || is_user_hltv(id) ? NOBODY : UNCHECKED;
	g_told[id] = false;
}

public client_authorized(id)
{
	if (g_state[id] == NOBODY) return;
	g_state[id] = UNCHECKED;
	g_told[id] = false;
	remember(id);
	check(id);
}

public client_disconnected(id)
{
	g_state[id] = NOBODY;
}

// account returns the account of a player if nobody else could have it.
account(id, dest[], size)
{
	get_user_authid(id, dest, size);
	if (!g_accounts || (!equal(dest, "STEAM_0:", 8) && !equal(dest, "STEAM_1:", 8)) || equal(dest[8], "0:0")) dest[0] = 0;
}

// remember keeps who somebody was for the moment after they are banned.
remember(id)
{
	new authid[35], who[35], ip[16], name[32], text[128], number[12];
	get_user_authid(id, authid, charsmax(authid));
	account(id, who, charsmax(who));
	get_user_ip(id, ip, charsmax(ip), 1);
	get_user_name(id, name, charsmax(name));
	formatex(text, charsmax(text), "%s^t%s^t%s", ip, who, name);
	formatex(number, charsmax(number), "#%d", get_user_userid(id));
	TrieSetString(g_seen, number, text);
	TrieSetString(g_seen, authid, text);
	TrieSetString(g_seen, ip, text);
}

check(id)
{
	new ip[16], who[35], name[32], field[110], body[600];
	get_user_ip(id, ip, charsmax(ip), 1);
	if (!is_ip(ip)) // the player of a server that is not dedicated
	{
		g_state[id] = CHECKED;
		return;
	}
	account(id, who, charsmax(who));
	get_user_name(id, name, charsmax(name));
	encode(field, charsmax(field), name);
	new n = formatex(body, charsmax(body), "ip=%s&service=%s&name=%s", ip, g_service, field);
	encode(field, charsmax(field), who);
	formatex(body[n], charsmax(body) - n, "&client_id=%s", field);
	if (request(CHECK, "/v1/simple/connection", body, id)) g_state[id] = ASKING;
}

onCheck(id, status, const text[])
{
	if (status != 200)
	{
		new ip[16], ends;
		get_user_ip(id, ip, charsmax(ip), 1);
		g_state[id] = UNCHECKED;
		if (TrieGetCell(g_bans, ip, ends) && (!ends || ends > get_systime())) kick(id, g_message);
		return;
	}
	g_state[id] = CHECKED;
	new action[8], score[8], rest[64], why[256];
	parse(text, action, charsmax(action), score, charsmax(score));
	if (!equal(action, "block")) return;
	new at = strlen(action) + strlen(score) + 2;
	if (at < strlen(text)) copy(rest, charsmax(rest), text[at]);
	trim(rest);
	if (equal(rest, "wait ", 5))
	{
		new minutes = (str_to_num(rest[5]) + 59) / 60;
		formatex(why, charsmax(why), "You can join again in %d minute%s.", minutes, minutes == 1 ? "" : "s");
	}
	else if (rest[0] && g_appeal[0]) formatex(why, charsmax(why), "%s %s %s", g_message, g_appeal, rest);
	else copy(why, charsmax(why), g_message);
	kick(id, why);
}

kick(id, const why[])
{
	new text[190];
	copy(text, charsmax(text), why);
	// These would end the text, or start another command.
	replace_all(text, charsmax(text), "^"", "'");
	replace_all(text, charsmax(text), ";", ",");
	for (new i = 0; text[i]; i++) if (0 < text[i] < ' ') text[i] = ' ';
	server_cmd("kick #%d ^"%s^"", get_user_userid(id), text);
}

// ------------------------------------------------------- what is done all the time

public tick()
{
	// On a server that AMX Mod X does not know, client_disconnected is missing.
	for (new id = 1; id <= MaxClients; id++)
	{
		if (g_state[id] != NOBODY && !is_user_connected(id) && !is_user_connecting(id)) g_state[id] = NOBODY;
	}
	sync();
	followLog();
	sendBan();
	if (!g_listing && get_systime() - g_listed_at >= LIST_TIME)
	{
		g_listed_at = get_systime();
		TrieClear(g_copy);
		copy(g_copyVersion, charsmax(g_copyVersion), g_version);
		askList(0);
	}
	if (g_working != 1) return;
	for (new id = 1; id <= MaxClients; id++)
	{
		// Those who came while Trapcat was down or busy.
		if (g_state[id] == UNCHECKED && is_user_connected(id)) check(id);
	}
}

// sync tells Trapcat who is on the server, so that commands find them. The
// answer says who must be kicked.
sync()
{
	if (g_syncing) return;
	new body[SEND - 700], field[110], n, news;
	n = formatex(body, charsmax(body), "utf8=1&service=%s&session=%s&players=", g_service, g_session);
	for (new id = 1; id <= MaxClients; id++)
	{
		if (g_state[id] == NOBODY)
		{
			if (g_listed[id]) n += formatex(body[n], charsmax(body) - n, "%d%%0A", id);
			g_told[id] = false;
			continue;
		}
		if (g_told[id] || news >= 6) continue;
		new ip[16], who[35], name[32];
		get_user_ip(id, ip, charsmax(ip), 1);
		account(id, who, charsmax(who));
		get_user_name(id, name, charsmax(name));
		encode(field, charsmax(field), who);
		n += formatex(body[n], charsmax(body) - n, "%d%%09%d%%09%s%%09%s%%09", id, get_user_userid(id), ip, field);
		for (new i = 0; name[i]; i++) if (0 < name[i] < ' ') name[i] = ' ';
		encode(field, charsmax(field), name);
		n += formatex(body[n], charsmax(body) - n, "%s%%0A", field);
		g_told[id] = g_listed[id] = true;
		news++;
	}
	g_syncing = request(SYNC, "/v1/simple/sync", body);
	if (!g_syncing) forget();
}

// forget makes the next sync send all players again.
forget()
{
	for (new id = 1; id <= MaxClients; id++) g_told[id] = false;
}

onSync(status, const text[])
{
	g_syncing = false;
	if (status != 200)
	{
		forget();
		return;
	}
	new line[256], at = nextLine(text, 0, line, charsmax(line));
	if (!equal(line, g_session)) // Trapcat was restarted and knows nobody
	{
		copy(g_session, charsmax(g_session), line);
		arrayset(g_listed, false, sizeof g_listed);
		forget();
		return;
	}
	for (new id = 1; id <= MaxClients; id++) if (g_state[id] == NOBODY) g_listed[id] = false;
	while (text[at])
	{
		at = nextLine(text, at, line, charsmax(line));
		new number[8], serial[12];
		parse(line, number, charsmax(number), serial, charsmax(serial));
		new id = str_to_num(number);
		if (1 <= id <= MaxClients && g_state[id] != NOBODY && get_user_userid(id) == str_to_num(serial))
		{
			kick(id, line[strlen(number) + strlen(serial) + 2]);
		}
	}
}

// The copy of the ban list, for when Trapcat is down.
askList(offset)
{
	new body[128], version[60];
	encode(version, charsmax(version), g_copyVersion);
	formatex(body, charsmax(body), "version=%s&offset=%d&limit=%d", version, offset, PAGE);
	g_listing = request(LIST, "/v1/simple/bans", body);
}

onList(status, const text[])
{
	g_listing = false;
	new line[64], version[48], next[12];
	new at = nextLine(text, 0, line, charsmax(line));
	if (status != 200 || equal(line, "same")) return; // on 409 the next round starts again
	parse(line, version, charsmax(version), next, charsmax(next));
	while (text[at])
	{
		at = nextLine(text, at, line, charsmax(line));
		new ip[48], ends[24];
		parse(line, ip, charsmax(ip), ends, charsmax(ends));
		// A time that does not fit in a number here is decades away.
		if (is_ip(ip)) TrieSetCell(g_copy, ip, strlen(ends) > 10 || (strlen(ends) == 10 && strcmp(ends, "2147483647") > 0) ? 0 : str_to_num(ends));
	}
	copy(g_copyVersion, charsmax(g_copyVersion), version);
	if (str_to_num(next))
	{
		askList(str_to_num(next));
		return;
	}
	new Trie:old = g_bans;
	g_bans = g_copy;
	g_copy = old;
	copy(g_version, charsmax(g_version), version);
}

// --------------------------------------------------------------------- bans

// followLog reads what is new in the log of AMX Mod X. Its ban commands and
// menus, and other plugins like them, note there whom an admin banned.
followLog(bool:skip = false)
{
	new path[160], date[12], line[512];
	get_time("%Y%m%d", date, charsmax(date));
	get_localinfo("amxx_logs", path, charsmax(path));
	format(path, charsmax(path), "%s/L%s.log", path, date);
	if (!equal(path, g_log)) // a new day
	{
		copy(g_log, charsmax(g_log), path);
		g_logged = 0;
	}
	new file = fopen(path, "rb");
	if (!file) return;
	fseek(file, 0, SEEK_END);
	new end = ftell(file);
	if (skip || end < g_logged) g_logged = end;
	if (end > g_logged)
	{
		fseek(file, g_logged, SEEK_SET);
		while (fgets(file, line, charsmax(line)))
		{
			// L 12/30/2026 - 22:06:53: [admincmd.amxx] Ban: ...
			new at = contain(line, ".amxx] ");
			if (at > 0) onLog(line[at + 7]);
		}
		g_logged = ftell(file);
	}
	fclose(file);
}

// plugin_log sees the log of the server, where these lines are with amxx_logging 3.
public plugin_log()
{
	new line[512];
	read_logdata(line, charsmax(line));
	new at = contain(line, ".amxx] ");
	if (g_ready && 0 < at < 40) onLog(line[at + 7]);
}

// onLog takes over a ban. The line is one of these, and names have no quotes:
//   Ban: "Admin<1><STEAM_0:1:2><>" ban and kick "Tom<2><STEAM_0:1:3><>" (minutes "30") (reason "x")
//   Cmd: "Admin<1><STEAM_0:1:2><>" ban "STEAM_0:1:3" (minutes "30") (reason "x")
onLog(const line[])
{
	new part[96], admin[48], key[96], minutes[12], why[128], at, bool:kicked = equal(line, "Ban: ^"", 6) != 0;
	if (!kicked && !equal(line, "Cmd: ^"", 6)) return;
	at = quoted(line, 0, admin, charsmax(admin));
	if (!equal(line[at], kicked ? " ban and kick ^"" : " ban ^"", kicked ? 15 : 6)) return;
	at = quoted(line, at, key, charsmax(key));
	at = quoted(line, at, minutes, charsmax(minutes));
	quoted(line, at, why, charsmax(why));
	if (kicked) // only the number of the player is sure to be from the server
	{
		if (!userid(key, part, charsmax(part))) return;
		formatex(key, charsmax(key), "#%s", part);
	}
	if (userid(admin, part, charsmax(part)) && equal(part, "0")) admin = "console";

	new ip[16], who[35], name[32], text[128], rest[128];
	if (TrieGetString(g_seen, key, text, charsmax(text)))
	{
		strtok2(text, ip, charsmax(ip), rest, charsmax(rest), '^t');
		strtok2(rest, who, charsmax(who), name, charsmax(name), '^t');
	}
	else if (is_ip(key)) copy(ip, charsmax(ip), key);
	else
	{
		log_amx("%s was banned while not on the server, so the IP is not known. Ban them in Trapcat too.", key);
		return;
	}
	ban(ip, who, name, why, max(str_to_num(minutes), 0) * 60, admin);
}

// quoted copies the next text in quotes and returns where it ends.
quoted(const line[], at, text[], size)
{
	text[0] = 0;
	while (line[at] && line[at] != '^"') at++;
	if (!line[at]) return at;
	at++;
	new n;
	while (line[at] && line[at] != '^"')
	{
		if (n < size) text[n++] = line[at];
		at++;
	}
	text[n] = 0;
	return line[at] ? at + 1 : at;
}

// userid turns "Name<2><STEAM_0:1:3><>" into a name and returns the number.
// The name can have < in it too, so it is read from the end.
bool:userid(text[], number[], size)
{
	new at = strlen(text), n;
	while (at > 0 && n < 3) if (text[--at] == '<') n++;
	if (n < 3) return false;
	copyc(number, size, text[at + 1], '>');
	text[at] = 0;
	return true;
}

ban(const ip[], const who[], const name[], const why[], seconds, const admin[])
{
	new body[BAN_LENGTH], field[200], n;
	n = formatex(body, charsmax(body), "ip=%s&duration_seconds=%d", ip, seconds);
	encode(field, charsmax(field), who);
	n += formatex(body[n], charsmax(body) - n, "&client_id=%s", field);
	encode(field, charsmax(field), name);
	n += formatex(body[n], charsmax(body) - n, "&name=%s", field);
	encode(field, charsmax(field), admin);
	n += formatex(body[n], charsmax(body) - n, "&banned_by=%s", field);
	encode(field, charsmax(field), why);
	formatex(body[n], charsmax(body) - n, "&reason=%s", field);
	if (ArraySize(g_waiting) >= MAX_BANS) ArrayDeleteItem(g_waiting, g_banning ? 1 : 0);
	ArrayPushString(g_waiting, body);
	sendBan();
}

// sendBan sends the oldest ban that is waiting.
sendBan()
{
	if (g_banning || !ArraySize(g_waiting)) return;
	new body[BAN_LENGTH];
	ArrayGetString(g_waiting, 0, body, charsmax(body));
	g_banning = request(BAN, "/v1/simple/ban", body);
}

onBan(status, const text[])
{
	g_banning = false;
	if (!status || status == 401 || status >= 500) return; // again later
	ArrayDeleteItem(g_waiting, 0);
	if (status == 201) log_amx("A ban of this server now counts in Trapcat too.");
	else log_amx("Trapcat did not take a ban: %s", text);
	sendBan();
}

waitingFile(path[], size)
{
	get_datadir(path, size);
	add(path, size, "/trapcat-waiting.txt");
}

// A change of the map ends all plugins, so waiting bans go to a file.
saveWaiting()
{
	new path[160], body[BAN_LENGTH];
	waitingFile(path, charsmax(path));
	if (file_exists(path)) delete_file(path);
	if (!ArraySize(g_waiting)) return;
	new file = fopen(path, "wt");
	for (new i = 0; file && i < ArraySize(g_waiting); i++)
	{
		ArrayGetString(g_waiting, i, body, charsmax(body));
		fprintf(file, "%s^n", body);
	}
	if (file) fclose(file);
}

loadWaiting()
{
	new path[160], body[BAN_LENGTH];
	waitingFile(path, charsmax(path));
	new file = fopen(path, "rt");
	while (file && fgets(file, body, charsmax(body)))
	{
		trim(body);
		if (body[0]) ArrayPushString(g_waiting, body);
	}
	if (!file) return;
	fclose(file);
	delete_file(path); // or a ban that is lifted later would come back
}

// trapcat_ban(id, const reason[], days, const admin[]) for other plugins.
// 0 days is forever. It also kicks.
public plugin_natives()
{
	register_library("trapcat");
	register_native("trapcat_ban", "nativeBan");
}

public bool:nativeBan(plugin, params)
{
	new id = get_param(1), ip[16], who[35], name[32], why[128], admin[32];
	if (!g_ready || id < 1 || id > MaxClients || g_state[id] == NOBODY) return false;
	get_string(2, why, charsmax(why));
	get_string(4, admin, charsmax(admin));
	get_user_ip(id, ip, charsmax(ip), 1);
	account(id, who, charsmax(who));
	get_user_name(id, name, charsmax(name));
	ban(ip, who, name, why, get_param(3) * 86400, admin);
	kick(id, g_message);
	return true;
}

// ----------------------------------------------------------------- commands

public onSay(id)
{
	new line[192];
	read_args(line, charsmax(line));
	remove_quotes(line);
	if (line[0] != '/') return PLUGIN_CONTINUE;
	new name[16];
	copyc(name, charsmax(name), line[1], ' ');
	for (new i = 0; i < sizeof COMMANDS; i++)
	{
		if (equali(name, COMMANDS[i]))
		{
			command(id, name, line[1], true);
			return PLUGIN_HANDLED;
		}
	}
	return PLUGIN_CONTINUE;
}

public onCommand(id)
{
	new name[16], args[192], line[210];
	read_argv(0, name, charsmax(name));
	read_args(args, charsmax(args));
	trim(args);
	formatex(line, charsmax(line), "%s %s", name, args);
	trim(line);
	command(id, name, line, false);
	return PLUGIN_HANDLED;
}

command(id, const name[], const line[], bool:chat)
{
	new body[1000], text[640];
	if (!g_ready)
	{
		say(id, chat, "Trapcat is not running. The log of the server says why.");
		return;
	}
	if (!id) // the console of the server needs no rights
	{
		quote(text, charsmax(text), line);
		formatex(body, charsmax(body), "{^"command^":%s}", text);
		if (!request(CONSOLE, "/v1/commands", body)) say(0, false, "Trapcat is busy. Try again.");
		return;
	}
	new needs = equali(name, "tckick") || equali(name, "tccd") || equali(name, "tchelp") ? ADMIN_KICK : ADMIN_BAN;
	encode(text, charsmax(text), line);
	formatex(body, charsmax(body), "utf8=1&session=%s&player=%d&serial=%d&admin=%d&command=%s",
		g_session, id, get_user_userid(id), get_user_flags(id) & needs ? 1 : 0, text);
	g_chat[id] = chat;
	if (!request(COMMAND, "/v1/simple/command", body, id)) say(id, chat, "Trapcat is busy. Try again.");
}

say(id, bool:chat, const text[])
{
	new line[180], at;
	do
	{
		at = nextLine(text, at, line, charsmax(line));
		if (!id) server_print("[Trapcat] %s", line);
		else if (chat) client_print(id, print_chat, "[Trapcat] %s", line);
		else console_print(id, "[Trapcat] %s", line);
	}
	while (text[at]);
}

// ----------------------------------------------------------------- requests

// request starts a request and returns at once. The answer goes to finish.
bool:request(kind, const path[], const body[], who = 0)
{
	new i, error;
	while (i < SLOTS && g_kind[i] != FREE) i++;
	// Players leave room for the questions that must not wait.
	if (i >= SLOTS || (kind == CHECK && i >= SLOTS - 3)) return false;
	g_socket[i] = socket_open(g_host, g_port, SOCKET_TCP, error, SOCK_NON_BLOCKING);
	if (g_socket[i] < 0) return false;
	g_kind[i] = kind;
	g_who[i] = who;
	g_userid[i] = who ? get_user_userid(who) : 0;
	g_sent[i] = false;
	g_until[i] = get_gametime() + TIMEOUT;
	g_length[i] = 0;
	new head[400];
	if (kind == CONSOLE) formatex(head, charsmax(head), "Content-Type: application/json^r^nAuthorization: Bearer %s", g_auth);
	else formatex(head, charsmax(head), "Content-Type: application/x-www-form-urlencoded");
	new length = strlen(body) + (kind == CONSOLE ? 0 : 7 + strlen(g_token));
	new n = formatex(g_out[i], SEND - 1, "POST %s HTTP/1.0^r^nHost: %s:%d^r^n%s^r^nContent-Length: %d^r^n^r^n", path, g_host, g_port, head, length);
	if (kind != CONSOLE) n += formatex(g_out[i][n], SEND - 1 - n, "token=%s&", g_token);
	copy(g_out[i][n], SEND - 1 - n, body);
	return true;
}

public poll()
{
	for (new i = 0; i < SLOTS; i++)
	{
		if (g_kind[i] == FREE) continue;
		if (!g_sent[i] && socket_is_writable(g_socket[i], 0))
		{
			new length = strlen(g_out[i]);
			if (socket_send(g_socket[i], g_out[i], length) != length)
			{
				finish(i);
				continue;
			}
			g_sent[i] = true;
		}
		new bool:ended = get_gametime() > g_until[i] || get_gametime() < g_until[i] - 60.0;
		while (g_sent[i] && !ended && socket_is_readable(g_socket[i], 0))
		{
			new part[1024], got = socket_recv(g_socket[i], part, charsmax(part));
			if (got <= 0 || g_length[i] + got >= RECEIVE) ended = true;
			for (new k = 0; k < got && g_length[i] < RECEIVE - 1; k++) g_in[i][g_length[i]++] = part[k];
		}
		if (ended) finish(i);
	}
}

finish(i)
{
	new kind = g_kind[i], id = g_who[i], status, at;
	socket_close(g_socket[i]);
	g_in[i][g_length[i]] = 0;
	// HTTP/1.0 200 OK, the headers, an empty line and the answer.
	if (equal(g_in[i], "HTTP/1.", 7) && (at = contain(g_in[i], "^r^n^r^n")) > 0)
	{
		status = str_to_num(g_in[i][9]);
		at += 4;
	}
	else at = g_length[i];
	static text[RECEIVE];
	copy(text, charsmax(text), g_in[i][at]);
	g_kind[i] = FREE; // what comes next may need it
	if (status != 409) note(status, text);
	new bool:here = !id || (is_user_connected(id) || is_user_connecting(id)) && get_user_userid(id) == g_userid[i];
	switch (kind)
	{
		case CHECK: if (here) onCheck(id, status, text);
		case SYNC: onSync(status, text);
		case LIST: onList(status, text);
		case BAN: onBan(status, text);
		case COMMAND: if (here) say(id, g_chat[id], status == 200 ? text : "Trapcat does not answer.");
		case CONSOLE:
		{
			if (status == 200) unquote(text, charsmax(text), "^"text^":");
			say(0, false, status == 200 ? text : "Trapcat does not answer.");
		}
	}
}

// note writes to the log when Trapcat stops or starts to answer.
note(status, const text[])
{
	new now = 200 <= status < 300;
	if (now == g_working) return;
	g_working = now;
	if (now) log_amx("Connected.");
	else if (!status) log_amx("NOT WORKING: no answer from Trapcat at %s:%d. Is it running?", g_host, g_port);
	else if (status == 401) log_amx("NOT WORKING: the token is wrong. Copy it from the Trapcat config to configs/trapcat.ini.");
	else log_amx("NOT WORKING: Trapcat answered %d %s", status, text);
}

// --------------------------------------------------------------------- text

bool:is_ip(const text[])
{
	new dots, digits;
	for (new i = 0; text[i]; i++)
	{
		if (text[i] == '.') dots++;
		else if (isdigit(text[i])) digits++;
		else return false;
	}
	return dots == 3 && digits >= 4;
}

// encode makes text safe for a form: everything but letters and digits becomes %XX.
encode(dest[], size, const text[])
{
	static const HEX[] = "0123456789ABCDEF";
	new n;
	for (new i = 0; text[i] && n < size - 2; i++)
	{
		new c = text[i] & 0xFF;
		if ('0' <= c <= '9' || 'A' <= c <= 'Z' || 'a' <= c <= 'z') dest[n++] = c;
		else
		{
			dest[n++] = '%';
			dest[n++] = HEX[c >> 4];
			dest[n++] = HEX[c & 15];
		}
	}
	dest[n] = 0;
}

// quote makes a JSON string.
quote(dest[], size, const text[])
{
	new n;
	dest[n++] = '^"';
	for (new i = 0; text[i] && n < size - 3; i++)
	{
		new c = text[i];
		if (c == '^"' || c == '\') dest[n++] = '\';
		dest[n++] = 0 < c < ' ' ? ' ' : c;
	}
	dest[n++] = '^"';
	dest[n] = 0;
}

// unquote replaces JSON with one of its texts.
unquote(text[], size, const name[])
{
	new n, i = contain(text, name);
	if (i < 0) return;
	for (i += strlen(name) + 1; text[i] && text[i] != '^"' && n < size; i++)
	{
		new c = text[i];
		if (c == '\')
		{
			c = text[++i];
			if (c == 'n') c = '^n';
			else if (c == 'u') // only signs such as < are sent like this
			{
				new hex[5];
				copy(hex, 4, text[i + 1]);
				c = strtol(hex, _, 16) & 0xFF;
				i += 4;
			}
		}
		text[n++] = c;
	}
	text[n] = 0;
}

// nextLine copies a line and returns where the next one starts.
nextLine(const text[], at, line[], size)
{
	new n;
	while (text[at] && text[at] != '^n')
	{
		if (n < size && text[at] != '^r') line[n++] = text[at];
		at++;
	}
	line[n] = 0;
	return text[at] ? at + 1 : at;
}
