-- Trapcat for game servers scripted in Lua. Asks Trapcat about every player
-- before they get in. The settings are in trapcat.cfg, see README.md.

local address = GetConvar('trapcat_address', '127.0.0.1:8787')
local token = GetConvar('trapcat_token', '')
local service = GetConvar('trapcat_service', '')
local accountType = GetConvar('trapcat_identifier', 'license')
local message = GetConvar('trapcat_message', 'You cannot join this server.')
local appeal = GetConvar('trapcat_appeal', 'To appeal, give an admin this code:')
local strict = GetConvar('trapcat_strict', '0') == '1'
local followTxAdmin = GetConvar('trapcat_txadmin', '1') == '1'

local ANSWER_TIME = 5000 -- ms that a player waits at most
local LIST_TIME = 30 -- seconds between two looks at the ban list
local MAX_BANS = 100 -- waiting for Trapcat to be back

local base = address:find('://', 1, true) and address or 'http://' .. address

-- players has everybody on the server: serial, ip, account, name, whether
-- Trapcat knows them (sent) and whether it let them in (checked).
local players, gone, passed = {}, {}, {}
local serials, session = 0, ''
local bans, bansVersion = {}, '' -- a copy, for when Trapcat is down
local listed = 0 -- when the copy was made; 0 makes a new one
local waiting = {} -- bans that Trapcat does not have yet
local working -- nil until the first answer

local function log(text) print('[trapcat] ' .. text) end

local function encode(text)
	return (tostring(text):gsub('[^%w%-_%.~]', function(c) return ('%%%02X'):format(c:byte()) end))
end

-- state notes in the log when Trapcat stops or starts to answer.
local function state(ok, why)
	if ok ~= working then
		log(ok and 'Connected.' or 'NOT WORKING: ' .. why)
	end
	working = ok
end

-- post sends a form. done gets the text of the answer, or nil and the status.
local function post(path, fields, done)
	local body = { 'token=' .. encode(token) }
	for name, value in pairs(fields) do
		body[#body + 1] = name .. '=' .. encode(value)
	end
	local answered = false
	local function finish(status, text, detail)
		if answered then return end
		answered = true
		if status >= 200 and status < 300 then
			state(true)
			return done(text or '')
		end
		if status == 401 then
			state(false, 'the token is wrong. Copy it from the Trapcat config to trapcat.cfg.')
		elseif status == 0 then
			state(false, 'no answer from Trapcat at ' .. address .. '. Is it running?')
		elseif status ~= 409 then
			state(false, 'Trapcat answered ' .. status .. ' ' .. tostring(detail or text or ''))
		end
		done(nil, status)
	end
	SetTimeout(ANSWER_TIME, function() finish(0) end)
	PerformHttpRequest(base .. path, function(status, text, _, detail)
		finish(tonumber(status) or 0, text, detail)
	end, 'POST', table.concat(body, '&'), { ['Content-Type'] = 'application/x-www-form-urlencoded' }, { followLocation = false })
end

-- identifier returns for example 'license:1f2e...', or nil.
local function identifier(list, kind)
	for _, id in ipairs(list or {}) do
		if id:sub(1, #kind + 1) == kind .. ':' then return id end
	end
end

local function describe(source, name)
	local ids = GetPlayerIdentifiers(source)
	local ip = identifier(ids, 'ip')
	ip = ip and ip:sub(4) or GetPlayerEndpoint(source) or ''
	ip = ip:match('^(%d+%.%d+%.%d+%.%d+)') or ip:match('^%[(.-)%]') or ip
	name = tostring(name or GetPlayerName(source) or ''):gsub('%^%d', ''):gsub('%c', ' ')
	return { ip = ip, account = identifier(ids, accountType) or '', name = name }
end

-- network returns the first half of an IPv6 address, which is what a ban covers.
local function network(ip)
	local head, tail = ip:match('^(.-)::(.*)$')
	local groups = {}
	for g in (head or ip):gmatch('%x+') do groups[#groups + 1] = g end
	if head then
		local after = {}
		for g in tail:gmatch('%x+') do after[#after + 1] = g end
		for _ = #groups + #after + 1, 8 do groups[#groups + 1] = '0' end
		for _, g in ipairs(after) do groups[#groups + 1] = g end
	end
	for i = 1, 4 do groups[i] = tonumber(groups[i] or '0', 16) or 0 end
	return ('%x:%x:%x:%x/64'):format(groups[1], groups[2], groups[3], groups[4])
end

local function inCopy(ip)
	local ends = bans[ip] or (ip:find(':', 1, true) and bans[network(ip)])
	return ends ~= nil and ends ~= false and (ends == 0 or ends > os.time())
end

-- judge asks about a player. done gets the text for a player who must stay
-- out, or nil. The second value is false if Trapcat did not answer.
local function judge(p, id, done)
	post('/v1/simple/connection', { ip = p.ip, service = service, name = p.name, client_id = p.account }, function(text)
		if not text then
			if inCopy(p.ip) then return done(message, false) end
			return done(strict and 'The ban check does not work at the moment. Try again later.' or nil, false)
		end
		local action, score, rest = text:match('^(%a+) (%d+) ?([^\r\n]*)')
		TriggerEvent('trapcat:result', id, action, tonumber(score))
		if action ~= 'block' then return done(nil, true) end
		local wait = rest:match('^wait (%d+)')
		if wait then
			local minutes = math.ceil(tonumber(wait) / 60)
			return done(('You can join again in %d minute%s.'):format(minutes, minutes == 1 and '' or 's'), true)
		end
		if rest ~= '' and appeal ~= '' then
			return done(message .. ' ' .. appeal .. ' ' .. rest, true)
		end
		done(message, true)
	end)
end

AddEventHandler('playerConnecting', function(name, _, deferrals)
	local id = source
	deferrals.defer()
	Wait(0) -- the server needs a moment after each step
	deferrals.update('Checking...')
	local finished = false
	judge(describe(id, name), id, function(refused, answered)
		finished = true
		passed[tostring(id)] = answered and not refused or nil
		Wait(0)
		if refused then
			log(('%s was refused.'):format(tostring(name)))
			deferrals.done(refused)
		else
			deferrals.done()
		end
	end)
	-- An error above must not keep an honest player waiting forever.
	SetTimeout(ANSWER_TIME + 5000, function()
		if not finished then deferrals.done() end
	end)
end)

local function add(id, checked)
	local p = describe(id)
	serials = serials + 1
	p.serial, p.checked = serials, checked
	players[id] = p
end

-- A player who got in has a new number.
AddEventHandler('playerJoining', function(old)
	add(tonumber(source), passed[tostring(old)] or false)
	passed[tostring(old)] = nil
end)

AddEventHandler('playerDropped', function()
	local id = tonumber(source)
	passed[tostring(source)] = nil
	if players[id] then
		gone[id] = players[id]
		gone[id].left = os.time()
		players[id] = nil
	end
end)

-- recheck asks about those who got in while Trapcat was down, or before
-- this script was started.
local function recheck()
	for id, p in pairs(players) do
		if not p.checked and not p.asking then
			p.asking = true
			judge(p, id, function(refused, answered)
				p.asking, p.checked = false, answered
				if refused and answered and players[id] == p then DropPlayer(tostring(id), refused) end
			end)
		end
	end
end

-- sync tells Trapcat who is on the server, so that commands find them, and
-- gets who must be kicked.
local function sync(done)
	local here = {}
	for _, id in ipairs(GetPlayers()) do
		id = tonumber(id)
		here[id] = true
		if not players[id] then add(id, false) end
	end
	local lines, news, left = {}, {}, {}
	for id, p in pairs(players) do
		if not here[id] then
			players[id], gone[id], p.left = nil, p, os.time()
		elseif not p.sent and #lines < 100 then
			lines[#lines + 1] = table.concat({ id, p.serial, p.ip, p.account, p.name }, '\t')
			news[#news + 1] = p
		end
	end
	for id, p in pairs(gone) do
		if p.sent and not players[id] then
			lines[#lines + 1] = tostring(id)
			left[#left + 1] = p
		elseif os.time() - p.left > 60 then
			gone[id] = nil
		end
	end
	post('/v1/simple/sync', { service = service, session = session, players = table.concat(lines, '\n'), utf8 = 1 }, function(text)
		if not text then return done() end
		local first, rest = text:match('^(%S+)\r?\n?(.*)$')
		if first ~= session then -- Trapcat was restarted and knows nobody
			session = first or ''
			for _, p in pairs(players) do p.sent = false end
			for _, p in pairs(gone) do p.sent = false end
			return done()
		end
		for _, p in ipairs(news) do p.sent = true end
		for _, p in ipairs(left) do p.sent = false end
		for id, serial, why in rest:gmatch('(%d+) (%d+) ([^\r\n]*)') do
			local p = players[tonumber(id)]
			if p and p.serial == tonumber(serial) then DropPlayer(id, why) end
		end
		recheck()
		done()
	end)
end

-- copyBans keeps a copy of the ban list for when Trapcat is down.
local function copyBans(offset, version, copy)
	post('/v1/simple/bans', { version = version, offset = offset, limit = 1000 }, function(text)
		if not text or text:match('^same%s*$') then return end -- on 409 the next round starts again
		local v, next = text:match('^(%S+) (%d+)')
		if not v then return end
		for what, ends in text:gsub('^[^\n]*\n?', ''):gmatch('(%S+) (%d+)') do
			copy[what:find('/', 1, true) and network(what:gsub('/.*', '')) or what] = tonumber(ends)
		end
		if next ~= '0' then return copyBans(tonumber(next), v, copy) end
		bans, bansVersion = copy, v
	end)
end

-- sendBans sends the oldest ban, and then the next.
local sending = false
local function sendBans()
	local ban = waiting[1]
	if not ban or sending then return end
	sending = true
	post('/v1/simple/ban', ban, function(text, status)
		sending = false
		if not text and (status == 0 or status == 401 or status >= 500) then return end -- again later
		table.remove(waiting, 1)
		if text then
			listed = 0
			log(('Banned %s (%s).'):format(ban.name, ban.reason))
		end
		sendBans()
	end)
end

local function ban(p, reason, seconds, admin)
	if #waiting >= MAX_BANS then table.remove(waiting, 1) end
	waiting[#waiting + 1] = {
		ip = p.ip, name = p.name, client_id = p.account, reason = tostring(reason or ''),
		duration_seconds = math.floor(seconds or 0), banned_by = tostring(admin or ''),
	}
	sendBans()
end

-- exports.trapcat:ban(player, reason, days, admin) for the ban command of
-- another script. Without days it is forever. It also kicks.
exports('ban', function(id, reason, days, admin)
	id = tonumber(id)
	local p = players[id] or gone[id]
	if not p then return false end
	ban(p, reason, (tonumber(days) or 0) * 86400, admin)
	if players[id] then DropPlayer(tostring(id), message) end
	return true
end)

-- Bans that are made with txAdmin.
AddEventHandler('txAdmin:events:playerBanned', function(data)
	if not followTxAdmin or type(data) ~= 'table' then return end
	local id = tonumber(data.targetNetId)
	local p = id and (players[id] or gone[id])
	if not p then
		local ip = identifier(data.targetIds, 'ip')
		if not ip then
			return log(('%s was banned while not on the server, so their IP is not known. Ban them in Trapcat too.'):format(tostring(data.targetName)))
		end
		p = { ip = ip:sub(4), account = identifier(data.targetIds, accountType) or '', name = tostring(data.targetName or '') }
	end
	local seconds = 0
	if tonumber(data.expiration) then
		seconds = tonumber(data.expiration) - os.time()
		if seconds <= 0 then return end
	end
	ban(p, data.reason, seconds, data.author)
end)

AddEventHandler('txAdmin:events:actionRevoked', function(data)
	if followTxAdmin and type(data) == 'table' and data.actionType == 'ban' then
		log(('The ban of %s was lifted in txAdmin. Lift it in Trapcat too: tcunban %s'):format(tostring(data.playerName), tostring(data.playerName)))
	end
end)

local function say(id, text)
	for line in text:gmatch('[^\r\n]+') do
		TriggerClientEvent('chat:addMessage', id, { color = { 74, 222, 128 }, args = { 'Trapcat', line } })
	end
end

-- isAdmin must not ask for 'command.tcban': the server gives that right to
-- everybody as soon as the command is registered below.
local function isAdmin(source, name)
	for _, right in ipairs({ 'command', 'trapcat.' .. name }) do
		local allowed = IsPlayerAceAllowed(tostring(source), right)
		if allowed == true or allowed == 1 then return true end
	end
	return false
end

-- Commands. From the console of the server they need no rights.
local function command(name)
	RegisterCommand(name, function(source, _, raw)
		raw = raw:gsub('^/', '')
		if source == 0 then
			PerformHttpRequest(base .. '/v1/commands', function(status, text)
				local answer = status == 200 and json.decode(text)
				listed = 0
				log(answer and answer.text or 'Trapcat does not answer (' .. tostring(status) .. ').')
			end, 'POST', json.encode({ command = raw }), { ['Content-Type'] = 'application/json', Authorization = 'Bearer ' .. token })
			return
		end
		local p = players[source]
		if not p then return end
		local admin = isAdmin(source, name) and 1 or 0
		post('/v1/simple/command', { session = session, player = source, serial = p.serial, admin = admin, command = raw, utf8 = 1 }, function(text)
			listed = 0
			say(source, text or 'Trapcat does not answer.')
		end)
	end, false)
end
for _, name in ipairs({ 'tc', 'tcban', 'tctban', 'tckick', 'tccd', 'tcunban', 'tcinfo', 'tcplayers', 'tchelp' }) do command(name) end

CreateThread(function()
	if token == '' then
		return log('NOT RUNNING: trapcat_token is not set. Add "exec trapcat.cfg" to server.cfg, above "ensure trapcat".')
	end
	local busy = false
	while true do
		if not busy then
			busy = true
			sync(function() busy = false end)
			sendBans()
		end
		if os.time() - listed >= LIST_TIME then
			listed = os.time()
			copyBans(0, bansVersion, {})
		end
		Wait(1000)
	end
end)
