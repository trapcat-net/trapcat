fx_version 'cerulean'
games { 'gta5', 'rdr3' }
rdr3_warning 'I acknowledge that this is a prerelease build of RedM, and I am aware my resources *will* become incompatible once RedM ships.'

name 'trapcat'
author 'trapcat-net'
description 'Stops banned players from coming back with a new IP or VPN'
url 'https://github.com/trapcat-net/trapcat'

-- Everything runs on the server. Players download nothing.
server_only 'yes'
server_script 'server.lua'
