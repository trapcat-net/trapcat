/*
 * Trapcat as a filterscript: works next to your gamemode without changing it.
 * https://github.com/trapcat-net/trapcat, AGPL-3.0. See README.md in the folder above.
 *
 * trapcat.amx is this file, ready to use. To compile it yourself, replace
 * <server> with your server's own library and its HTTP functions.
 *
 * Trapcat recognizes players much better if it knows their account. For that,
 * add this line to your gamemode where a login or registration succeeded:
 *
 *   CallRemoteFunction("TrapcatLogin", "ii", playerid, accountid);
 */

#include <server>

#define TRAPCAT_TELL CallRemoteFunction	// so that the gamemode can use OnTrapcatResult
#include <trapcat>

forward TrapcatLogin(playerid, accountid);
forward TrapcatBan(playerid, reason[], days);

public OnFilterScriptInit()
{
	if (!Trapcat_Init()) return 1;
	// The script was loaded while the server is running.
	for (new i = 0; i < MAX_PLAYERS; i++)
	{
		if (IsPlayerConnected(i)) Trapcat_Check(i);
	}
	return 1;
}

public OnPlayerConnect(playerid)
{
	Trapcat_Check(playerid);
	return 1;
}

// accountid is the number of the account in your database, from 1.
public TrapcatLogin(playerid, accountid)
{
	if (accountid < 1) return 0;
	new account[12];
	format(account, sizeof (account), "%d", accountid);
	Trapcat_SetAccount(playerid, account);
	return 1;
}

// Optional, for a ban command that should also ban in Trapcat:
//   CallRemoteFunction("TrapcatBan", "isi", playerid, "cheating", 7);
// The reason must not be empty. 0 days is forever. It also kicks.
public TrapcatBan(playerid, reason[], days)
{
	return Trapcat_Ban(playerid, reason, days);
}
