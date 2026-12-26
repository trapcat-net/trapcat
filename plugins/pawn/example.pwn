// The four places where a server script uses Trapcat. Copy the marked lines
// into your own script.

// Your server's library comes first, including its HTTP functions:
// #include <...>
#include <trapcat>

main() {}

public OnGameModeInit()
{
	Trapcat_Init(); // <-- 1
	return 1;
}

public OnPlayerConnect(playerid)
{
	Trapcat_Check(playerid); // <-- 2
	return 1;
}

// Your own function that runs after a correct password or a new registration.
forward OnPlayerLogin(playerid, accountid);
public OnPlayerLogin(playerid, accountid)
{
	new account[12];
	format(account, sizeof (account), "%d", accountid);
	Trapcat_SetAccount(playerid, account); // <-- 3
	return 1;
}

// Your own ban command.
forward AdminBan(playerid, const reason[], days);
public AdminBan(playerid, const reason[], days)
{
	SendClientMessage(playerid, 0xFF6347FF, "You are banned.");
	Trapcat_Ban(playerid, reason, days); // <-- 4, also kicks
	return 1;
}

// Optional: tell admins in the game, or decide yourself.
public OnTrapcatResult(playerid, action, score)
{
	if (action == TRAPCAT_FLAG) printf("Player %d looks suspicious, score %d", playerid, score);

	// Trapcat is down. To let nobody in meanwhile, remove the slashes:
	// if (action == TRAPCAT_NO_ANSWER) Kick(playerid);

	return 0; // 1 = do not kick a blocked player
}
