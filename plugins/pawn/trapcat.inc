/*
 * Trapcat for servers scripted in Pawn: stops banned users from coming back.
 * https://github.com/trapcat-net/trapcat, AGPL-3.0. See README.md in this folder.
 *
 * Include it after your server's own library, which must have HTTP().
 *
 *   Trapcat_Init()                          in OnGameModeInit
 *   Trapcat_Check(playerid)                 in OnPlayerConnect
 *   Trapcat_SetAccount(playerid, account[]) after a login or registration
 *   Trapcat_Ban(playerid, reason[], days, admin[])  to ban someone, days = 0 is forever
 *   Trapcat_Command(playerid, cmdtext[])    in OnPlayerCommandText, for /tcban and the others
 *   Trapcat_Dialog(playerid, dialogid, response, listitem, inputtext)
 *                                           in OnDialogResponse, for the panel /tc
 *   Trapcat_SetAdmin(playerid, true)        lets a player use these commands
 *
 * Optional: public OnTrapcatResult(playerid, action, score)
 */

#if defined _trapcat_included
	#endinput
#endif
#define _trapcat_included

#if !defined HTTP_POST
	#error Include your server library and its HTTP functions before trapcat.inc
#endif

// What OnTrapcatResult is told.
#define TRAPCAT_NO_ANSWER	(0)	// Trapcat is down and the IP is not in the copy of the ban list
#define TRAPCAT_ALLOW		(1)
#define TRAPCAT_FLAG		(2)	// suspicious, but let in
#define TRAPCAT_BLOCK		(3)	// kicked, unless OnTrapcatResult returns 1

// Settings. To change one, define it before including this file.
#if !defined TRAPCAT_FILE
	#define TRAPCAT_FILE		"trapcat.ini"	// in scriptfiles
#endif
#if !defined TRAPCAT_MESSAGE
	#define TRAPCAT_MESSAGE		"You cannot join this server."
#endif
#if !defined TRAPCAT_APPEAL
	#define TRAPCAT_APPEAL		"To appeal, give an admin this code:"	// "" = do not show it
#endif
#if !defined TRAPCAT_TIMEOUT
	#define TRAPCAT_TIMEOUT		(2000)	// ms to wait for an answer
#endif
#if !defined TRAPCAT_SYNC
	#define TRAPCAT_SYNC		(30000)	// ms between updates of the copy of the ban list
#endif
#if !defined TRAPCAT_KICK_DELAY
	#define TRAPCAT_KICK_DELAY	(500)	// ms, so that the player still gets the message
#endif
#if !defined TRAPCAT_MAX_BANS
	#define TRAPCAT_MAX_BANS	(10000)	// size of the copy; the newest bans are kept
#endif

#if !defined TRAPCAT_POLL
	#define TRAPCAT_POLL		(1000)	// ms between questions for new commands
#endif

// The number of the panel's dialog. No other dialog of the server may have it.
#if !defined TRAPCAT_DIALOG
	#define TRAPCAT_DIALOG		(28787)
#endif

// Who is told the result: OnTrapcatResult in the same script, or with
// CallRemoteFunction in every script.
#if !defined TRAPCAT_TELL
	#define TRAPCAT_TELL		CallLocalFunction
#endif

#define TRAPCAT_MAX_ACCOUNT	(65)
#define TRAPCAT_MAX_UNSENT	(16)
#define TRAPCAT_BODY		(1200)
#define TRAPCAT_AT_ONCE		(50)	// players asked about again at a time
#define TRAPCAT_PAGE		(50)	// bans per request; a longer answer would not fit on Pawn's stack

forward OnTrapcatResult(playerid, action, score);
forward Trapcat_OnAnswer(index, status, data[]);
forward Trapcat_OnBan(index, status, data[]);
forward Trapcat_OnList(index, status, data[]);
forward Trapcat_OnTimeout(index);
forward Trapcat_Sync();
forward Trapcat_Poll();
forward Trapcat_OnPoll(index, status, data[]);
forward Trapcat_OnCommand(index, status, data[]);
forward Trapcat_OnPanel(index, status, data[]);
forward Trapcat_Kick(playerid, start);

static stock const Trapcat_Appeal[] = TRAPCAT_APPEAL;
static stock const Trapcat_Commands[][] = {
	"/tcban", "/tctban", "/tckick", "/tccd", "/tcunban", "/tcinfo", "/tchelp"
};

static stock
	bool:Trapcat_Ready,
	bool:Trapcat_Down,		// only so that the log says it once
	Trapcat_Address[65],
	Trapcat_Token[385],		// already encoded
	Trapcat_Service[193],	// already encoded
	Trapcat_Panel[32],		// the command that opens the panel
	Trapcat_Request[TRAPCAT_BODY + 400],	// not on the stack, which is small
	Trapcat_URL[128],

	// Requests of a player are numbered. Answers to numbers before Start
	// belong to an earlier player with the same playerid.
	Trapcat_Last[MAX_PLAYERS],
	Trapcat_Start[MAX_PLAYERS],
	Trapcat_Waiting[MAX_PLAYERS],	// request without an answer so far, or 0
	bool:Trapcat_Unchecked[MAX_PLAYERS],
	bool:Trapcat_Kicking[MAX_PLAYERS],
	Trapcat_Account[MAX_PLAYERS][TRAPCAT_MAX_ACCOUNT],

	// Bans that Trapcat has not confirmed yet.
	Trapcat_Unsent[TRAPCAT_MAX_UNSENT][TRAPCAT_BODY],
	bool:Trapcat_Sending[TRAPCAT_MAX_UNSENT],

	// The copy of the ban list. A new one is loaded into the other half.
	Trapcat_BanIP[2][TRAPCAT_MAX_BANS],
	Trapcat_BanEnd[2][TRAPCAT_MAX_BANS],	// Unix time, 0 = never
	Trapcat_Bans[2],
	Trapcat_Copy,
	Trapcat_Version[48],
	Trapcat_NewVersion[48],
	Trapcat_ListIndex,
	Trapcat_ListTime,	// when the running update was started, 0 = none

	// Trapcat is told who is on the server, so that commands find them.
	Trapcat_Session[32],
	Trapcat_News[MAX_PLAYERS],	// 0 = Trapcat knows, 1 = to be sent, 2 = on the way
	bool:Trapcat_Listed[MAX_PLAYERS],
	Trapcat_PollIndex,
	Trapcat_PollTime,		// when the running question was sent, 0 = none
	Trapcat_PollPause,		// questions to skip after a failure
	bool:Trapcat_IsAdmin[MAX_PLAYERS],
	Trapcat_Asked[MAX_PLAYERS],	// when a command was sent, 0 = answered
	Trapcat_Screen[MAX_PLAYERS];	// the dialog of the panel that a player sees, or 0

// ------------------------------------------------------------------- text

static stock Trapcat_Log(status, const data[])
{
	if (status == 400)
	{
		printf("[trapcat] NOT WORKING: %s", data);
		return;
	}
	if (Trapcat_Down) return;
	Trapcat_Down = true;
	if (status == 401) print("[trapcat] NOT WORKING: wrong token in scriptfiles/" TRAPCAT_FILE);
	else printf("[trapcat] Trapcat does not answer (%d). Using the copy of the ban list: %d IPs", status, Trapcat_Bans[Trapcat_Copy]);
}

// Adds the name and account to a request.
static stock Trapcat_AddPlayer(playerid, body[])
{
	new name[MAX_PLAYER_NAME + 1], text[TRAPCAT_MAX_ACCOUNT * 3];
	GetPlayerName(playerid, name, sizeof (name));
	Trapcat_Encode(text, name, sizeof (text));
	strcat(body, "&name=", TRAPCAT_BODY);
	strcat(body, text, TRAPCAT_BODY);
	Trapcat_Encode(text, Trapcat_Account[playerid], sizeof (text));
	strcat(body, "&client_id=", TRAPCAT_BODY);
	strcat(body, text, TRAPCAT_BODY);
}

// Makes text safe for a form: everything but letters and digits becomes %XX.
static stock Trapcat_Encode(dest[], const source[], size)
{
	new n, c;
	for (new i = 0; (c = source[i] & 0xFF) != 0 && n < size - 3; i++)
	{
		if ('0' <= c <= '9' || 'A' <= c <= 'Z' || 'a' <= c <= 'z') dest[n++] = c;
		else
		{
			dest[n++] = '%';
			dest[n++] = Trapcat_Hex(c >>> 4);
			dest[n++] = Trapcat_Hex(c & 0xF);
		}
	}
	dest[n] = '\0';
}

static stock Trapcat_Hex(digit)
{
	return digit < 10 ? '0' + digit : 'A' + digit - 10;
}

// Reads "key = value" and returns whether the line is about this key.
static stock bool:Trapcat_Setting(const line[], const key[], value[], size = sizeof (value))
{
	new from = strlen(key), to = strlen(line);
	if (strcmp(line, key, true, from)) return false;
	while (line[from] == ' ' || line[from] == '\t') from++;
	if (line[from++] != '=') return false;
	while (line[from] == ' ' || line[from] == '\t') from++;
	while (to > from && line[to - 1] <= ' ') to--;
	strmid(value, line, from, to, size);
	return true;
}

// Copies the next word and returns where the one after it starts.
static stock Trapcat_Word(const data[], pos, word[], size)
{
	new n;
	while (data[pos] > ' ')
	{
		if (n < size - 1) word[n++] = data[pos];
		pos++;
	}
	word[n] = '\0';
	while (data[pos] && data[pos] <= ' ') pos++;
	return pos;
}

// Copies the rest of the line and returns where the next one starts.
static stock Trapcat_Line(const data[], pos, line[], size)
{
	new n;
	while (data[pos] && data[pos] != '\n')
	{
		if (n < size - 1 && data[pos] != '\r') line[n++] = data[pos];
		pos++;
	}
	line[n] = '\0';
	return data[pos] ? pos + 1 : pos;
}

// Turns an IPv4 address into a number. Returns 0 for anything else.
static stock Trapcat_ParseIP(const ip[])
{
	new result, part, dots, digits, i;
	do
	{
		if ('0' <= ip[i] <= '9')
		{
			part = part * 10 + ip[i] - '0';
			if (++digits > 3 || part > 255) return 0;
			continue;
		}
		if (!digits) return 0;
		result = result << 8 | part;
		part = digits = 0;
		if (ip[i] && (ip[i] != '.' || ++dots > 3)) return 0;
	}
	while (ip[i++]);
	return dots == 3 ? result : 0;
}

// Reads a Unix time. One that does not fit in a cell is decades away.
static stock Trapcat_ParseTime(const text[])
{
	new result;
	for (new i = 0; '0' <= text[i] <= '9'; i++)
	{
		if (result > (cellmax - 9) / 10) return cellmax;
		result = result * 10 + text[i] - '0';
	}
	return result;
}

static stock Trapcat_Remember(copy, ip, end)
{
	if (!ip || Trapcat_Bans[copy] >= TRAPCAT_MAX_BANS) return;
	Trapcat_BanIP[copy][Trapcat_Bans[copy]] = ip;
	Trapcat_BanEnd[copy][Trapcat_Bans[copy]] = end;
	Trapcat_Bans[copy]++;
}

static stock bool:Trapcat_InCopy(ip)
{
	if (!ip) return false;
	new now = gettime();
	for (new i = 0; i < Trapcat_Bans[Trapcat_Copy]; i++)
	{
		if (Trapcat_BanIP[Trapcat_Copy][i] == ip && (!Trapcat_BanEnd[Trapcat_Copy][i] || Trapcat_BanEnd[Trapcat_Copy][i] > now)) return true;
	}
	return false;
}

// ---------------------------------------------------------------- functions

// Reads the settings and gets the ban list. Returns false if a setting is missing.
stock bool:Trapcat_Init()
{
	new line[256], value[256], File:file;
	Trapcat_Address[0] = Trapcat_Token[0] = Trapcat_Service[0] = '\0';
	Trapcat_Panel = "/tc";
	if (fexist(TRAPCAT_FILE) && (file = fopen(TRAPCAT_FILE, io_read)))
	{
		while (fread(file, line))
		{
			if (Trapcat_Setting(line, "address", value)) strmid(Trapcat_Address, value, 0, strlen(value), sizeof (Trapcat_Address));
			else if (Trapcat_Setting(line, "token", value)) Trapcat_Encode(Trapcat_Token, value, sizeof (Trapcat_Token));
			else if (Trapcat_Setting(line, "service", value)) Trapcat_Encode(Trapcat_Service, value, sizeof (Trapcat_Service));
			else if (Trapcat_Setting(line, "panel", value)) strmid(Trapcat_Panel, value, 0, strlen(value), sizeof (Trapcat_Panel));
		}
		fclose(file);
	}
	if (!Trapcat_Address[0] || !Trapcat_Token[0])
	{
		print("[trapcat] NOT RUNNING: set address and token in scriptfiles/" TRAPCAT_FILE);
		return false;
	}
	if (!Trapcat_Ready)
	{
		Trapcat_Ready = true;
		SetTimer("Trapcat_Sync", TRAPCAT_SYNC, true);
		SetTimer("Trapcat_Poll", TRAPCAT_POLL, true);
	}
	Trapcat_Sync();
	return true;
}

// Asks Trapcat about a player who just connected, by IP and name.
stock Trapcat_Check(playerid)
{
	if (Trapcat_Last[playerid] > cellmax / MAX_PLAYERS - 1000) Trapcat_Last[playerid] = 0;
	Trapcat_Start[playerid] = Trapcat_Last[playerid] + 1;
	Trapcat_Waiting[playerid] = 0;
	Trapcat_Unchecked[playerid] = false;
	Trapcat_Kicking[playerid] = false;
	Trapcat_Account[playerid][0] = '\0';
	Trapcat_IsAdmin[playerid] = false;
	Trapcat_Asked[playerid] = 0;
	Trapcat_Screen[playerid] = 0;
	Trapcat_News[playerid] = 1;
	if (!IsPlayerNPC(playerid)) Trapcat_Ask(playerid);
}

// Asks again, now with the player's account. Call it only once the password
// is checked, or somebody could use the account of another player.
stock Trapcat_SetAccount(playerid, const account[])
{
	if (!IsPlayerConnected(playerid) || IsPlayerNPC(playerid)) return;
	strmid(Trapcat_Account[playerid], account, 0, strlen(account), TRAPCAT_MAX_ACCOUNT);
	Trapcat_News[playerid] = 1;
	Trapcat_Ask(playerid);
}

// Lets a player use /tcban and the other commands until they leave. Server
// (RCON) admins and the accounts in the Trapcat config can do so anyway.
stock Trapcat_SetAdmin(playerid, bool:admin)
{
	if (IsPlayerConnected(playerid)) Trapcat_IsAdmin[playerid] = admin;
}

static stock bool:Trapcat_CanAsk(playerid)
{
	if (!Trapcat_Ready || !Trapcat_Session[0])
	{
		SendClientMessage(playerid, 0xFF6347FF, "Trapcat is not connected. Nothing was done.");
		return false;
	}
	if (Trapcat_Asked[playerid] && gettime() - Trapcat_Asked[playerid] < 10)
	{
		SendClientMessage(playerid, 0xFF6347FF, "Wait for the answer to your last command.");
		return false;
	}
	return true;
}

// Carries out a command such as "/tcban Tom cheating". Returns false if it is
// not one of Trapcat's, or the player cannot be an admin.
stock bool:Trapcat_Command(playerid, const cmdtext[])
{
	new length, found;
	while (cmdtext[length] > ' ') length++;
	for (new i = 0; i < sizeof (Trapcat_Commands); i++)
	{
		if (length == strlen(Trapcat_Commands[i]) && !strcmp(cmdtext, Trapcat_Commands[i], true, length)) found = 1;
	}
	if (length && length == strlen(Trapcat_Panel) && !strcmp(cmdtext, Trapcat_Panel, true, length)) found = 2;
	new bool:admin = Trapcat_IsAdmin[playerid] || IsPlayerAdmin(playerid);
	if (!found || (!admin && !Trapcat_Account[playerid][0])) return false;
	if (found == 2)
	{
		Trapcat_AskPanel(playerid, 0, 0, 0, "");
		return true;
	}
	if (!Trapcat_CanAsk(playerid)) return true;
	new text[128 * 3 + 1];
	Trapcat_Encode(text, cmdtext, sizeof (text));
	format(Trapcat_Request, sizeof (Trapcat_Request), "token=%s&session=%s&player=%d&serial=%d&admin=%d&command=%s", Trapcat_Token, Trapcat_Session, playerid, Trapcat_Start[playerid], admin ? 1 : 0, text);
	Trapcat_AskFor(playerid, "command", "Trapcat_OnCommand");
	return true;
}

// Goes on after an answer to the panel. Returns false if the dialog is not
// Trapcat's.
stock bool:Trapcat_Dialog(playerid, dialogid, response, listitem, const inputtext[])
{
	if (dialogid != TRAPCAT_DIALOG) return false;
	new screen = Trapcat_Screen[playerid];
	Trapcat_Screen[playerid] = 0;
	if (screen) Trapcat_AskPanel(playerid, screen, response ? 1 : 0, listitem, inputtext);
	return true;
}

// Bans a player by IP, name and account, and kicks them. If Trapcat is down,
// the ban is sent later. Returns false if it could not be kept. admin is the
// name of the one who bans, shown to other admins in Trapcat.
stock bool:Trapcat_Ban(playerid, const reason[], days = 0, const admin[] = "")
{
	if (!IsPlayerConnected(playerid)) return false;
	new slot, ip[46], text[385], seconds;
	while (slot < TRAPCAT_MAX_UNSENT && Trapcat_Unsent[slot][0]) slot++;
	GetPlayerIp(playerid, ip, sizeof (ip));
	if (!Trapcat_Ready || slot == TRAPCAT_MAX_UNSENT)
	{
		printf("[trapcat] BAN NOT SAVED for %s: %s", ip, Trapcat_Ready ? ("too many bans are waiting for Trapcat") : ("not running"));
		return false;
	}

	if (days > 24000) days = 0; // more seconds than a cell can hold
	if (days > 0) seconds = days * 86400;
	Trapcat_Remember(Trapcat_Copy, Trapcat_ParseIP(ip), seconds ? gettime() + seconds : 0);
	format(Trapcat_Unsent[slot], TRAPCAT_BODY, "ip=%s&duration_seconds=%d&reason=", ip, seconds);
	Trapcat_Encode(text, reason, sizeof (text));
	strcat(Trapcat_Unsent[slot], text, TRAPCAT_BODY);
	Trapcat_AddPlayer(playerid, Trapcat_Unsent[slot]);
	if (admin[0])
	{
		new name[MAX_PLAYER_NAME * 3 + 1];
		Trapcat_Encode(name, admin, sizeof (name));
		strcat(Trapcat_Unsent[slot], "&banned_by=", TRAPCAT_BODY);
		strcat(Trapcat_Unsent[slot], name, TRAPCAT_BODY);
	}
	Trapcat_SendBan(slot);

	Trapcat_KickSoon(playerid);
	return true;
}

// ----------------------------------------------------------------- players

static stock Trapcat_Ask(playerid)
{
	if (!Trapcat_Ready || Trapcat_Kicking[playerid]) return;
	new ip[46];
	GetPlayerIp(playerid, ip, sizeof (ip));
	format(Trapcat_Request, sizeof (Trapcat_Request), "token=%s&service=%s&ip=%s", Trapcat_Token, Trapcat_Service, ip);
	Trapcat_AddPlayer(playerid, Trapcat_Request);
	format(Trapcat_URL, sizeof (Trapcat_URL), "%s/v1/simple/connection", Trapcat_Address);

	new number = ++Trapcat_Last[playerid], index = number * MAX_PLAYERS + playerid;
	Trapcat_Waiting[playerid] = number;
	Trapcat_Unchecked[playerid] = true;
	if (HTTP(index, HTTP_POST, Trapcat_URL, Trapcat_Request, "Trapcat_OnAnswer")) SetTimerEx("Trapcat_OnTimeout", TRAPCAT_TIMEOUT, false, "i", index);
	else Trapcat_NoAnswer(playerid);
}

public Trapcat_OnAnswer(index, status, data[])
{
	new playerid = index % MAX_PLAYERS, number = index / MAX_PLAYERS;
	if (!IsPlayerConnected(playerid) || number < Trapcat_Start[playerid]) return 1;

	new action, score, code[16], wait;
	if (status == 200)
	{
		if (!strcmp(data, "allow ", false, 6)) action = TRAPCAT_ALLOW, score = strval(data[6]);
		else if (!strcmp(data, "flag ", false, 5)) action = TRAPCAT_FLAG, score = strval(data[5]);
		else if (!strcmp(data, "block ", false, 6))
		{
			action = TRAPCAT_BLOCK, score = strval(data[6]);
			// Behind the score, if Trapcat remembers the attempt.
			new pos = Trapcat_Word(data, Trapcat_Word(data, 6, code, sizeof (code)), code, sizeof (code));
			if (!strcmp(code, "wait") && code[0]) // a cooldown, with the seconds left
			{
				code[0] = '\0';
				wait = strval(data[pos]);
			}
		}
	}
	if (!action)
	{
		Trapcat_Log(status, data);
		if (number == Trapcat_Waiting[playerid]) Trapcat_NoAnswer(playerid);
		return 1;
	}
	// An answer that comes after the timeout still counts.
	if (number == Trapcat_Waiting[playerid]) Trapcat_Waiting[playerid] = 0;
	if (number == Trapcat_Last[playerid]) Trapcat_Unchecked[playerid] = false;
	Trapcat_Result(playerid, action, score, code, wait);
	return 1;
}

public Trapcat_OnTimeout(index)
{
	new playerid = index % MAX_PLAYERS;
	if (!IsPlayerConnected(playerid) || index / MAX_PLAYERS != Trapcat_Waiting[playerid]) return 1;
	Trapcat_Log(0, "");
	Trapcat_NoAnswer(playerid);
	return 1;
}

// Trapcat did not judge the player, so all that is left is the copy of the
// ban list. Trapcat_Sync asks again once Trapcat is back.
static stock Trapcat_NoAnswer(playerid)
{
	new ip[46];
	Trapcat_Waiting[playerid] = 0;
	GetPlayerIp(playerid, ip, sizeof (ip));
	if (Trapcat_InCopy(Trapcat_ParseIP(ip))) Trapcat_Result(playerid, TRAPCAT_BLOCK, 100);
	else Trapcat_Result(playerid, TRAPCAT_NO_ANSWER, 0);
}

static stock Trapcat_Result(playerid, action, score, const code[] = "", wait = 0)
{
	if (Trapcat_Kicking[playerid]) return;
	if (TRAPCAT_TELL("OnTrapcatResult", "iii", playerid, action, score) || action != TRAPCAT_BLOCK) return;
	if (!IsPlayerConnected(playerid) || Trapcat_Kicking[playerid]) return;
	if (wait > 0)
	{
		new again[64], minutes = (wait + 59) / 60;
		format(again, sizeof (again), "You can join again in %d minute%s.", minutes, minutes == 1 ? ("") : ("s"));
		SendClientMessage(playerid, 0xFF6347FF, again);
	}
	else SendClientMessage(playerid, 0xFF6347FF, TRAPCAT_MESSAGE);
	if (code[0] && Trapcat_Appeal[0])
	{
		new line[144];
		format(line, sizeof (line), "%s %s", Trapcat_Appeal, code);
		SendClientMessage(playerid, 0xFF6347FF, line);
	}
	Trapcat_KickSoon(playerid);
}

static stock Trapcat_KickSoon(playerid)
{
	Trapcat_Kicking[playerid] = true;
	SetTimerEx("Trapcat_Kick", TRAPCAT_KICK_DELAY, false, "ii", playerid, Trapcat_Start[playerid]);
}

public Trapcat_Kick(playerid, start)
{
	// Somebody else may have the playerid by now.
	if (IsPlayerConnected(playerid) && start == Trapcat_Start[playerid]) Kick(playerid);
	return 1;
}

// ---------------------------------------------------------------- commands

public Trapcat_Poll()
{
	// A question can hang. Do not pile up more of them.
	if (Trapcat_PollTime && gettime() - Trapcat_PollTime < 10) return 1;
	if (Trapcat_PollTime) Trapcat_PollFailed(); // no answer at all
	if (Trapcat_PollPause > 0)
	{
		Trapcat_PollPause--;
		return 1;
	}
	Trapcat_SendPoll();
	return 1;
}

// Tells Trapcat who joined, logged in or left, as far as it fits. The answer
// says who has to be kicked.
static stock Trapcat_SendPoll()
{
	format(Trapcat_Request, sizeof (Trapcat_Request), "token=%s&service=%s&session=%s&players=", Trapcat_Token, Trapcat_Service, Trapcat_Session);
	new length = strlen(Trapcat_Request), entry[420], text[TRAPCAT_MAX_ACCOUNT * 3], ip[46], name[MAX_PLAYER_NAME + 1];
	for (new i = 0; i < MAX_PLAYERS; i++)
	{
		new bool:here = Trapcat_Start[i] && IsPlayerConnected(i) && !IsPlayerNPC(i);
		if (here != Trapcat_Listed[i]) Trapcat_News[i] = 1;
		if (Trapcat_News[i] != 1) continue;
		if (here)
		{
			// Number, serial, IP, account and name, with tabs in between.
			GetPlayerIp(i, ip, sizeof (ip));
			Trapcat_Encode(text, Trapcat_Account[i], sizeof (text));
			format(entry, sizeof (entry), "%d%%09%d%%09%s%%09%s%%09", i, Trapcat_Start[i], ip, text);
			GetPlayerName(i, name, sizeof (name));
			Trapcat_Encode(text, name, sizeof (text));
			strcat(entry, text, sizeof (entry));
			strcat(entry, "%0A", sizeof (entry));
		}
		else format(entry, sizeof (entry), "%d%%0A", i);
		if (length + strlen(entry) >= sizeof (Trapcat_Request)) break;
		strcat(Trapcat_Request, entry, sizeof (Trapcat_Request));
		length += strlen(entry);
		Trapcat_News[i] = 2;
		Trapcat_Listed[i] = here;
	}
	format(Trapcat_URL, sizeof (Trapcat_URL), "%s/v1/simple/sync", Trapcat_Address);
	Trapcat_PollTime = gettime();
	if (!HTTP(++Trapcat_PollIndex, HTTP_POST, Trapcat_URL, Trapcat_Request, "Trapcat_OnPoll")) Trapcat_PollFailed();
}

static stock Trapcat_PollFailed()
{
	Trapcat_PollTime = 0;
	Trapcat_PollIndex++; // ignore a late answer
	Trapcat_PollPause = 5;
	for (new i = 0; i < MAX_PLAYERS; i++)
	{
		if (Trapcat_News[i] == 2) Trapcat_News[i] = 1;
	}
}

public Trapcat_OnPoll(index, status, data[])
{
	if (index != Trapcat_PollIndex) return 1;
	Trapcat_PollTime = 0;
	if (status != 200) // Trapcat_Sync writes to the log if Trapcat is down
	{
		Trapcat_PollFailed();
		return 1;
	}
	new word[32], text[145], pos = Trapcat_Word(data, 0, word, sizeof (word));
	if (!word[0]) return 1;
	new bool:fresh = !Trapcat_Session[0] || strcmp(word, Trapcat_Session) != 0, bool:more;
	if (fresh) strmid(Trapcat_Session, word, 0, strlen(word), sizeof (Trapcat_Session));
	for (new i = 0; i < MAX_PLAYERS; i++)
	{
		// Trapcat was restarted and knows nobody.
		if (fresh) Trapcat_News[i] = Trapcat_Listed[i] ? 1 : 0;
		else if (Trapcat_News[i] == 2) Trapcat_News[i] = 0;
		if (Trapcat_News[i] == 1) more = true;
	}
	while (data[pos])
	{
		pos = Trapcat_Word(data, pos, word, sizeof (word));
		new playerid = strval(word);
		pos = Trapcat_Word(data, pos, word, sizeof (word));
		new serial = strval(word);
		pos = Trapcat_Line(data, pos, text, sizeof (text));
		if (playerid < 0 || playerid >= MAX_PLAYERS || serial != Trapcat_Start[playerid]) continue;
		if (!IsPlayerConnected(playerid) || Trapcat_Kicking[playerid]) continue;
		SendClientMessage(playerid, 0xFF6347FF, text);
		Trapcat_KickSoon(playerid);
	}
	if (more && !fresh) Trapcat_SendPoll();
	return 1;
}

// Sends Trapcat_Request for an admin.
static stock Trapcat_AskFor(playerid, const path[], const callback[])
{
	format(Trapcat_URL, sizeof (Trapcat_URL), "%s/v1/simple/%s", Trapcat_Address, path);
	Trapcat_Asked[playerid] = gettime();
	if (!HTTP(Trapcat_Start[playerid] * MAX_PLAYERS + playerid, HTTP_POST, Trapcat_URL, Trapcat_Request, callback))
	{
		Trapcat_Asked[playerid] = 0;
		SendClientMessage(playerid, 0xFF6347FF, "Trapcat could not be asked. Nothing was done.");
	}
}

// Trapcat decides what the panel shows and what its buttons do, and checks
// each time that the player is an admin. Screen 0 opens the panel.
static stock Trapcat_AskPanel(playerid, screen, button, row, const input[])
{
	if (!Trapcat_CanAsk(playerid)) return;
	new text[128 * 3 + 1];
	Trapcat_Encode(text, input, sizeof (text));
	format(Trapcat_Request, sizeof (Trapcat_Request), "token=%s&session=%s&player=%d&serial=%d&admin=%d&dialog=%d&button=%d&row=%d&input=%s", Trapcat_Token, Trapcat_Session, playerid, Trapcat_Start[playerid], Trapcat_IsAdmin[playerid] || IsPlayerAdmin(playerid) ? 1 : 0, screen, button, row, text);
	Trapcat_AskFor(playerid, "panel", "Trapcat_OnPanel");
}

public Trapcat_OnPanel(index, status, data[])
{
	new playerid = index % MAX_PLAYERS;
	if (!IsPlayerConnected(playerid) || index / MAX_PLAYERS != Trapcat_Start[playerid]) return 1;
	Trapcat_Asked[playerid] = 0;
	if (status != 200)
	{
		SendClientMessage(playerid, 0xFF6347FF, status == 404 ? ("The panel needs Trapcat Build 18 or newer.") : ("Trapcat does not answer. Check whether the command worked."));
		return 1;
	}
	// Number and kind of the dialog, title, left and right button, text.
	new word[16], title[145], left[16], right[16], pos = Trapcat_Word(data, 0, word, sizeof (word));
	new screen = strval(word);
	pos = Trapcat_Line(data, pos, word, sizeof (word));
	new style = strval(word);
	pos = Trapcat_Line(data, pos, title, sizeof (title));
	if (!screen)
	{
		if (title[0]) SendClientMessage(playerid, 0xFF6347FF, title);
		return 1;
	}
	pos = Trapcat_Line(data, pos, left, sizeof (left));
	pos = Trapcat_Line(data, pos, right, sizeof (right));
	Trapcat_Screen[playerid] = screen;
	ShowPlayerDialog(playerid, TRAPCAT_DIALOG, style, title, data[pos], left, right);
	return 1;
}

public Trapcat_OnCommand(index, status, data[])
{
	new playerid = index % MAX_PLAYERS, text[145], pos;
	if (!IsPlayerConnected(playerid) || index / MAX_PLAYERS != Trapcat_Start[playerid]) return 1;
	Trapcat_Asked[playerid] = 0;
	if (status != 200)
	{
		SendClientMessage(playerid, 0xFF6347FF, "Trapcat does not answer. Check whether the command worked.");
		return 1;
	}
	while (data[pos])
	{
		pos = Trapcat_Line(data, pos, text, sizeof (text));
		if (text[0]) SendClientMessage(playerid, 0xFFFFFFFF, text);
	}
	return 1;
}

// ------------------------------------------------------------ unsent bans

static stock Trapcat_SendBan(slot)
{
	format(Trapcat_Request, sizeof (Trapcat_Request), "token=%s&%s", Trapcat_Token, Trapcat_Unsent[slot]);
	format(Trapcat_URL, sizeof (Trapcat_URL), "%s/v1/simple/ban", Trapcat_Address);
	Trapcat_Sending[slot] = bool:HTTP(slot, HTTP_POST, Trapcat_URL, Trapcat_Request, "Trapcat_OnBan");
}

public Trapcat_OnBan(index, status, data[])
{
	Trapcat_Sending[index] = false;
	if (status == 400 || status == 413) printf("[trapcat] BAN NOT SAVED, Trapcat refused it: %s (%s)", data, Trapcat_Unsent[index]);
	else if (status != 201)
	{
		Trapcat_Log(status, data);
		return 1; // Trapcat_Sync tries again
	}
	Trapcat_Unsent[index][0] = '\0';
	return 1;
}

// ---------------------------------------------------- copy of the ban list

public Trapcat_Sync()
{
	for (new i = 0; i < TRAPCAT_MAX_UNSENT; i++)
	{
		if (Trapcat_Unsent[i][0] && !Trapcat_Sending[i]) Trapcat_SendBan(i);
	}
	// A request can hang for a minute. Do not pile up more of them.
	if (Trapcat_ListTime && gettime() - Trapcat_ListTime < 90) return 1;
	Trapcat_GetList(0);
	return 1;
}

static stock Trapcat_GetList(offset)
{
	if (!offset) Trapcat_Bans[1 - Trapcat_Copy] = 0;
	format(Trapcat_Request, sizeof (Trapcat_Request), "token=%s&limit=%d&offset=%d&version=%s", Trapcat_Token, TRAPCAT_PAGE, offset, offset ? Trapcat_NewVersion : Trapcat_Version);
	format(Trapcat_URL, sizeof (Trapcat_URL), "%s/v1/simple/bans", Trapcat_Address);
	Trapcat_ListTime = gettime();
	if (!HTTP(++Trapcat_ListIndex, HTTP_POST, Trapcat_URL, Trapcat_Request, "Trapcat_OnList")) Trapcat_ListTime = 0;
}

public Trapcat_OnList(index, status, data[])
{
	if (index != Trapcat_ListIndex) return 1;
	Trapcat_ListTime = 0;
	if (status == 409) return 1; // a ban changed in between; start again next time
	if (status != 200)
	{
		Trapcat_Log(status, data);
		return 1;
	}
	if (Trapcat_Down)
	{
		Trapcat_Down = false;
		print("[trapcat] Trapcat answers again");
	}
	if (!strcmp(data, "same", false, 4))
	{
		Trapcat_AskAgain();
		return 1;
	}

	// First line: version, then where the next page starts. Then IP and end.
	new pos = Trapcat_Word(data, 0, Trapcat_NewVersion, sizeof (Trapcat_NewVersion)), word[64], end[24];
	pos = Trapcat_Word(data, pos, word, sizeof (word));
	new next = strval(word), other = 1 - Trapcat_Copy;
	while (data[pos])
	{
		pos = Trapcat_Word(data, pos, word, sizeof (word));
		pos = Trapcat_Word(data, pos, end, sizeof (end));
		if (word[0]) Trapcat_Remember(other, Trapcat_ParseIP(word), Trapcat_ParseTime(end));
	}
	if (next && Trapcat_Bans[other] < TRAPCAT_MAX_BANS)
	{
		Trapcat_GetList(next);
		return 1;
	}
	if (next) printf("[trapcat] More bans than TRAPCAT_MAX_BANS, the copy has the newest %d", TRAPCAT_MAX_BANS);
	Trapcat_Copy = other;
	strmid(Trapcat_Version, Trapcat_NewVersion, 0, strlen(Trapcat_NewVersion), sizeof (Trapcat_Version));
	printf("[trapcat] Connected, copy of the ban list: %d IPs", Trapcat_Bans[other]);
	Trapcat_AskAgain();
	return 1;
}

// Asks about everybody who came in while Trapcat did not answer.
static stock Trapcat_AskAgain()
{
	for (new i = 0, asked = 0; i < MAX_PLAYERS && asked < TRAPCAT_AT_ONCE; i++)
	{
		if (Trapcat_Unchecked[i] && !Trapcat_Waiting[i] && IsPlayerConnected(i)) Trapcat_Ask(i), asked++;
	}
}
