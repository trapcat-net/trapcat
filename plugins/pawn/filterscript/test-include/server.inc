// The part of a game server's library that Trapcat uses, so that the scripts
// can be compiled and checked without that library.

#define MAX_PLAYERS		(1000)
#define MAX_PLAYER_NAME	(24)
#define HTTP_POST		(2)

enum filemode { io_read, io_write, io_readwrite, io_append }

native print(const string[]);
native printf(const format[], {Float, _}:...);
native format(output[], len = sizeof output, const format[], {Float, _}:...);
native strlen(const string[]);
native strcmp(const string1[], const string2[], bool:ignorecase = false, length = cellmax);
native strcat(dest[], const source[], maxlength = sizeof (dest));
native strmid(dest[], const source[], start, end, maxlength = sizeof (dest));
native strval(const string[]);
native gettime(&hour = 0, &minute = 0, &second = 0);
native fexist(const filename[]);
native File:fopen(const filename[], filemode:mode = io_readwrite);
native bool:fclose(File:handle);
native fread(File:handle, string[], size = sizeof (string), bool:pack = false);
native SetTimer(const funcname[], interval, repeating);
native SetTimerEx(const funcname[], interval, repeating, const format[], {Float, _}:...);
native CallLocalFunction(const function[], const format[], {Float, _}:...);
native CallRemoteFunction(const function[], const format[], {Float, _}:...);
native HTTP(index, type, const url[], const data[], const callback[]);
native IsPlayerConnected(playerid);
native IsPlayerNPC(playerid);
native IsPlayerAdmin(playerid);
native GetPlayerName(playerid, name[], len = sizeof name);
native GetPlayerIp(playerid, ip[], len = sizeof ip);
native SendClientMessage(playerid, color, const message[]);
native ShowPlayerDialog(playerid, dialogid, style, const caption[], const info[], const button1[], const button2[]);
native Kick(playerid);

forward OnGameModeInit();
forward OnFilterScriptInit();
forward OnPlayerConnect(playerid);
forward OnPlayerCommandText(playerid, cmdtext[]);
forward OnDialogResponse(playerid, dialogid, response, listitem, inputtext[]);
