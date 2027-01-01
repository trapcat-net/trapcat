-- Runs server.lua outside a game server, against a real Trapcat.
-- lua_test.go starts it: lua test.lua ADDRESS TOKEN FILE. Needs curl.
-- FILE is where it may put the body of a request.
local address, token, name = arg[1], arg[2], arg[3]
local folder = arg[0]:match('^(.*[/\\])') or ''

-- A small stand-in for the game server. Time only passes in run().
local now, tasks, handlers, commands, exported = 0, {}, {}, {}, {}
local convars = { trapcat_address = address, trapcat_token = token }
local online, connecting, chat, dropped, output = {}, {}, {}, {}, {}
local down = false

local function resume(co, ...)
	local ok, wait = coroutine.resume(co, ...)
	if not ok then error(debug.traceback(co, wait), 0) end
	if coroutine.status(co) ~= 'dead' then
		tasks[#tasks + 1] = { at = now + wait, f = function() resume(co) end }
	end
end
local function start(f, ...) resume(coroutine.create(f), ...) end
local function run(ms)
	local stop = now + ms
	while true do
		local best
		for i, t in ipairs(tasks) do
			if t.at <= stop and (not best or t.at < tasks[best].at) then best = i end
		end
		if not best then break end
		local t = table.remove(tasks, best)
		now = math.max(now, t.at)
		t.f()
	end
	now = stop
end

local real = os.time()
os.time = function() return real + math.floor(now / 1000) end
print = function(...) output[#output + 1] = table.concat({ ... }, ' ') end
function Wait(ms) coroutine.yield(ms) end
function CreateThread(f) start(f) end
function SetTimeout(ms, f) tasks[#tasks + 1] = { at = now + ms, f = function() start(f) end } end
function GetConvar(name, default) return convars[name] or default end
function AddEventHandler(name, f) handlers[name] = f end
local open = {} -- rights that everybody has
function RegisterCommand(name, f, restricted)
	commands[name] = f
	if not restricted then open['command.' .. name] = true end -- as the real server does
end
function TriggerEvent(name, ...) if handlers[name] then handlers[name](...) end end
function TriggerClientEvent(name, id, data)
	assert(name == 'chat:addMessage')
	chat[#chat + 1] = id .. ' ' .. data.args[2]
end
exports = setmetatable({}, { __call = function(_, name, f) exported[name] = f end })
local function who(id) return online[tostring(id)] or connecting[tostring(id)] end
function GetPlayers()
	local out = {}
	for id in pairs(online) do out[#out + 1] = id end
	return out
end
function GetPlayerName(id) return who(id) and who(id).name end
function GetPlayerEndpoint(id) return who(id) and who(id).ip end
function GetPlayerIdentifiers(id)
	local p = who(id)
	return p and { 'steam:1', 'license:' .. p.license, 'ip:' .. p.ip } or {}
end
-- The real server answers with 1 or false.
function IsPlayerAceAllowed(id, what)
	local p = who(id)
	return (open[what] or p.right == what or (p.right == 'command' and what:find('^command') ~= nil)) and 1 or false
end
json = {
	encode = function(t) return ('{"command":"%s"}'):format(t.command) end,
	decode = function(s) return { text = s:match('"text":"(.-)"') } end,
}
local requests = 0
function PerformHttpRequest(url, done, method, data, headers)
	requests = requests + 1
	local status, body = 0, nil
	if not down then
		local f = assert(io.open(name, 'wb'))
		f:write(data)
		f:close()
		local head = ''
		for k, v in pairs(headers) do head = head .. (' -H "%s: %s"'):format(k, v) end
		local p = assert(io.popen(('curl -s -m 5 -w "\\n%%{http_code}" -X %s%s --data-binary "@%s" "%s"'):format(method, head, name, url), 'r'))
		local all = p:read('*a')
		p:close()
		body, status = all:match('^(.*)\n(%d+)%s*$')
		status = tonumber(status)
	end
	SetTimeout(5, function()
		if status >= 400 or status == 0 then return done(status, nil, {}, 'HTTP ' .. status .. ': ' .. tostring(body)) end
		done(status, body, {}, nil)
	end)
end

local last = 0
-- join returns why a player may not get in, or their number.
local function join(name, ip, license, right)
	last = last + 1
	local old, result, steps = tostring(65536 + last), nil, {}
	connecting[old] = { name = name, ip = ip, license = license, right = right }
	source = old
	start(handlers.playerConnecting, name, nil, {
		defer = function() steps[#steps + 1] = now end,
		update = function() assert(now >= steps[1]); steps[#steps + 1] = 'update' end,
		done = function(why) assert(not result, 'done twice'); result = why or true end,
	})
	source = nil
	run(20000)
	assert(result, name .. ' waits forever')
	if result ~= true then return result end
	online[tostring(last)], connecting[old] = connecting[old], nil
	source = tostring(last)
	handlers.playerJoining(old)
	source = nil
	return last
end
function DropPlayer(id, why)
	id = tostring(id)
	if not online[id] then return end
	dropped[#dropped + 1] = id .. ' ' .. why
	source = id
	handlers.playerDropped(why)
	source, online[id] = nil, nil
end
local function has(list, what) return table.concat(list, '\n'):find(what, 1, true) ~= nil end
local function check(what, ok, more)
	if not ok then
		error(('%s\nmore: %s\nlog:\n%s\nchat:\n%s\ndropped:\n%s'):format(what, tostring(more), table.concat(output, '\n'), table.concat(chat, '\n'), table.concat(dropped, '\n')), 0)
	end
	io.write('ok ', what, '\n')
end

online['500'] = { name = 'Early', ip = '192.0.2.50', license = 'early' }
dofile(folder .. 'server.lua')
run(3000)
check('it connects', has(output, 'Connected.'))

local boss = join('Boss', '192.0.2.1', 'boss', 'command')
local tom = join('^1T\195\171m & Co', '192.0.2.7', 'aaa')
check('honest players get in', type(boss) == 'number' and type(tom) == 'number', tom)
run(3000)
commands.tcban(tom, {}, 'tcban Boss')
run(1000)
check('only admins may use commands', has(chat, tom .. ' You may not use this command.'))
check('and nobody was banned', online[tostring(boss)] ~= nil)
local mod = join('Mod', '192.0.2.3', 'mod', 'trapcat.tcinfo')
run(3000)
commands.tckick(mod, {}, 'tckick ' .. tom)
run(2000)
check('a right for one command is only for that one', has(chat, mod .. ' You may not use this command.') and online[tostring(tom)] ~= nil)
commands.tcinfo(mod, {}, 'tcinfo ' .. tom)
run(1000)
check('and works for it', has(chat, mod .. ' ') and has(chat, '192.0.2.7'))
commands.tcinfo(boss, {}, 'tcinfo ' .. tom)
run(1000)
check('names keep their letters', has(chat, 'T\195\171m & Co'))
commands.tc(boss, {}, 'tc')
run(1000)
commands.tc(boss, {}, 'tc 1')
run(1000)
check('the panel is in the chat', has(chat, '1. Players online (') and has(chat, '1. Boss (player ' .. boss .. ')'))
commands.tcban(boss, {}, 'tcban ' .. tom .. ' cheating')
run(3000)
check('a ban kicks', has(dropped, tom .. ' '), dropped[1])
local why = join('Other', '198.51.100.20', 'aaa')
check('the same account stays out with a new IP and name', type(why) == 'string' and why:find('You cannot join this server. To appeal, give an admin this code: %w'), why)

local eve = join('Eve', '192.0.2.8', 'eee')
run(2000)
check('another script can ban', exported.ban(eve, 'spam', 7, 'Admin1') and not online[tostring(eve)])
run(2000)
check('and it counts', type(join('Eve', '198.51.100.21', 'eee')) == 'string')
check('nobody is banned who is not there', exported.ban(999, 'x') == false)

local max = join('Max', '192.0.2.9', 'mmm')
run(2000)
TriggerEvent('txAdmin:events:playerBanned', { author = 'Admin2', reason = 'aimbot', expiration = false, targetNetId = max, targetIds = { 'license:mmm' }, targetName = 'Max' })
DropPlayer(max, 'banned')
run(2000)
check('a ban from txAdmin counts', type(join('Max2', '198.51.100.22', 'mmm')) == 'string')
TriggerEvent('txAdmin:events:playerBanned', { author = 'Admin2', reason = 'x', expiration = false, targetIds = { 'license:zzz' }, targetName = 'Zoe' })
check('without an IP it says so', has(output, 'Zoe was banned while not on the server'))

commands.tcplayers(0, {}, 'tcplayers')
run(1000)
check('the console of the server works', has(output, 'Boss'))

run(31000) -- the ban list is copied
down = true
run(3000)
check('it notices that Trapcat is down', has(output, 'NOT WORKING: no answer'))
check('a banned IP stays out anyway', type(join('X', '192.0.2.7', 'xxx')) == 'string')
local sly = join('Sly', '198.51.100.23', 'aaa')
check('others get in', type(sly) == 'number')
local bob = join('Bob', '192.0.2.10', 'bbb')
exported.ban(bob, 'late', 0)
local before = #output
run(10000)
check('the log is not flooded', #output == before, #output - before)
down = false
run(4000)
check('a banned account is kicked when Trapcat is back', has(dropped, sly .. ' You cannot join'))
check('and the waiting ban is sent', type(join('Bob', '198.51.100.24', 'bbb')) == 'string')
check('honest players stay', online[tostring(boss)] and online['500'])
local count = requests
run(10000)
check('about one request a second', requests - count <= 12, requests - count)
io.write('everything works\n')
