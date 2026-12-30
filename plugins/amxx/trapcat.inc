// For other plugins on a server with Trapcat.
#if defined _trapcat_included
	#endinput
#endif
#define _trapcat_included

#pragma reqlib trapcat

/**
 * Bans a player in Trapcat by IP, account and name, and kicks them.
 *
 * @param id      Client index
 * @param reason  Why, for the admins
 * @param days    0 is forever
 * @param admin   Name of the admin
 *
 * @return        false if there is no such player, or Trapcat is not set up
 */
native bool:trapcat_ban(id, const reason[], days = 0, const admin[] = "");
