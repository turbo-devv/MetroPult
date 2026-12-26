-- Telemetry for a real driver's desk (Settings > "Пульт / телеметрия", off by default).
-- A client cannot reach the player's own computer, so the state of the cab is drawn: a magenta frame in a corner of the
-- screen, inside it 32 x 12 black and white cells = 48 bytes. The desktop program MetroPult reads the picture.
-- Bytes (little endian), version 1:
--   0 'M'  1 version  2 flags (1 in the cab, 2 test pattern, 4 limit known, 8 doors per car known, 16 the player types,
--   32 takes commands)  3 frame counter
--   4 u16 speed x10 km/h   6 u8 limit   7 u8 next limit (255 unknown)   8 u8 ARS code (255 unknown)
--   9 i8 controller   10 i8 reverser   11 u8 driver's crane 1-5   12 u16 НМ x100   14 u16 ТМ x100   16 u16 ТЦ x100 (atm)
--   18 i16 motor current, A   20 u16 contact rail, V   22 u8 battery, V   23 u8 rheostat position
--   24 8 bytes of lamps, bit n = LAMPS[n + 1], from bit 32 on STATES   32 u16 open doors left, 34 right (bit = car)
--   36 u8 cars (0 unknown)   37 u8 glow of the lamp РП, %   38 u8 commands taken so far
--   39 u8 answer to the last one   40-45 two controls of the cab: u16 hash of the id, u8 kind * 32 + position   46 u16 CRC-16/CCITT-FALSE of bytes 0-45
-- A cell is a bit, the highest bit of a byte first, rows from the top, white = 1.
-- The way back: the program types a command with keys the game does not use (see Commands).
local Players = game:GetService("Players")
local RunService = game:GetService("RunService")
local UserInputService = game:GetService("UserInputService")

local Settings = require(script.Parent.Settings)

local Telemetry = {}

local COLS, ROWS, BYTES = 32, 12, 48
local VERSION = 1
local LAMPS = {
	"L_RP", "L_LSN", "GreenRPLight", "L_LhRK", "L_LSD", "CabinHeatLight", "L_LST", "PneumoLight",
	"L_LVD", "L_LN", "AVULight", "L_LKT", "L_LKVD", "ring", "L_LRS", "ARS_OCh",
	"ARS_0", "ARS_40", "ARS_60", "ARS_70", "ARS_80", "OhSigLamp", "rkMove", "CustomD",
	"CustomE", "CustomF", "CustomG",
}
local STATES = {
	"powered", "arsOn", "speedOn", "lk", "asm", "horn", "epk", "derailed",
	"head", "tail", "salon", "mk", "cabLight", "panelLight", "wiper", "red", "emer",
}
local SS_STATES = { "bvOff", "park", "emerg" } -- bits 49-51
local ARS_LIMIT = { ARS_0 = 0, ARS_40 = 40, ARS_60 = 60, ARS_70 = 70, ARS_80 = 80 }

local function num(v: any): number
	return (typeof(v) == "number" and v == v) and v or 0
end
local function int(v: any, k: number, lo: number, hi: number): number
	return math.clamp(math.floor(num(v) * k + 0.5), lo, hi)
end

function Telemetry.Crc(b: buffer, n: number): number
	local crc = 0xFFFF
	for i = 0, n - 1 do
		crc = bit32.bxor(crc, bit32.lshift(buffer.readu8(b, i), 8))
		for _ = 1, 8 do
			crc = bit32.band(crc, 0x8000) ~= 0 and bit32.bxor(bit32.lshift(crc, 1), 0x1021) or bit32.lshift(crc, 1)
			crc = bit32.band(crc, 0xFFFF)
		end
	end
	return crc
end

local function setBit(b: buffer, at: number, n: number)
	local i = at + n // 8
	buffer.writeu8(b, i, bit32.bor(buffer.readu8(b, i), bit32.lshift(1, n % 8)))
end

-- s: the cab state of the server (Systems81717 CabState), nil when not in a cab
-- desk: {typing, taken, answer, list = up to two {hash, kind, pos}}
function Telemetry.Encode(s: any, counter: number, test: boolean?, desk: any?): buffer
	local b = buffer.create(BYTES)
	buffer.writeu8(b, 0, 0x4D)
	buffer.writeu8(b, 1, VERSION)
	buffer.writeu8(b, 3, counter % 256)
	buffer.writeu8(b, 7, 255)
	buffer.writeu8(b, 8, 255)
	local flags = test and 2 or 0
	if s then
		flags += 1
		local ss = s.ss or {}
		local lamps = s.lamps or {}
		local limit
		if s.arsOn then
			limit = ss.limit
			for id, v in ARS_LIMIT do
				if limit == nil and lamps[id] then
					limit = v
				end
			end
		end
		if limit then
			flags += 4
			buffer.writeu8(b, 6, int(limit, 1, 0, 254))
			if ss.nextLimit then
				buffer.writeu8(b, 7, int(ss.nextLimit, 1, 0, 254))
			end
		end
		if ss.code then
			buffer.writeu8(b, 8, int(ss.code, 1, 0, 254))
		end
		buffer.writeu16(b, 4, int(math.abs(num(s.speed)), 10, 0, 65535))
		buffer.writei8(b, 9, int(s.kv, 1, -127, 127))
		buffer.writei8(b, 10, int(s.rev, 1, -1, 1))
		buffer.writeu8(b, 11, int(s.valve, 1, 0, 255))
		buffer.writeu16(b, 12, int(s.nm, 100, 0, 65535))
		buffer.writeu16(b, 14, int(s.tm, 100, 0, 65535))
		buffer.writeu16(b, 16, int(s.tc, 100, 0, 65535))
		buffer.writei16(b, 18, int(s.I, 1, -32767, 32767))
		buffer.writeu16(b, 20, int(s.hv, 1000, 0, 65535))
		buffer.writeu8(b, 22, int(s.ctrlV, 1, 0, 255))
		buffer.writeu8(b, 23, int(s.rk, 1, 0, 255))
		for i, id in LAMPS do
			if lamps[id] then
				setBit(b, 24, i - 1)
			end
		end
		for i, id in STATES do
			if s[id] then
				setBit(b, 24, 31 + i)
			end
		end
		for i, id in SS_STATES do
			if ss[id] then
				setBit(b, 24, 48 + i)
			end
		end
		local f = s.cars and s.cars.f
		if f then
			flags += 8
			buffer.writeu8(b, 36, math.min(#f, 255))
			for i, v in f do
				if i <= 16 then
					if bit32.band(v, 8) ~= 0 then
						setBit(b, 32, i - 1)
					end
					if bit32.band(v, 16) ~= 0 then
						setBit(b, 34, i - 1)
					end
				end
			end
		end
		buffer.writeu8(b, 37, int(s.w18, 100, 0, 100))
	end
	if desk then
		flags += 32 + (desk.typing and 16 or 0)
		buffer.writeu8(b, 38, desk.taken % 256)
		buffer.writeu8(b, 39, desk.answer)
		for i, c in desk.list do
			buffer.writeu16(b, 37 + i * 3, c[1])
			buffer.writeu8(b, 39 + i * 3, c[2] * 32 + math.clamp(c[3], 0, 31))
		end
	end
	buffer.writeu8(b, 2, flags)
	buffer.writeu16(b, 46, Telemetry.Crc(b, 46))
	return b
end

-- the test pattern: every needle goes up and down in 20 s, the lamps light one after another
function Telemetry.Pattern(t: number): any
	local k = 1 - math.abs(t % 20 / 10 - 1)
	local lamps, s = {}, {} :: any
	lamps[LAMPS[math.floor(t * 2) % #LAMPS + 1]] = true
	s[STATES[math.floor(t * 2) % #STATES + 1]] = true
	s.lamps = lamps
	s.speed, s.nm, s.tm, s.tc = k * 100, k * 10, k * 6, k * 4
	s.I, s.hv, s.ctrlV, s.rk = k * 1000 - 500, k, k * 100, k * 18
	s.kv, s.rev, s.valve = math.floor(t) % 7 - 3, math.floor(t / 7) % 3 - 1, math.floor(t) % 5 + 1
	return s
end

-- Commands -------------------------------------------------------------------------------
-- Keypad * starts a command, then ten octal digits typed with the keys H J K U Y B M X (0-7):
--   6 digits: hash of the control (16 bits) * 4 + the two high bits of the argument   1 digit: operation
--   1 digit: the low bits of the argument   2 digits: the low 6 bits of the CRC of the first eight digits
-- Operations: 0 let go, 1 press, 2 off, 3 on, 4 flip, 5 step up, 6 step down, 7 set the position (argument).
-- The hash: h = 7, then h = (h * HASH + byte) % 65521 for every byte of the id. Handles: KV (position + 3), REV (position + 1), CRANE (1-5).
local START = Enum.KeyCode.KeypadMultiply
local DIGIT = {
	[Enum.KeyCode.H] = 0, [Enum.KeyCode.J] = 1, [Enum.KeyCode.K] = 2, [Enum.KeyCode.U] = 3,
	[Enum.KeyCode.Y] = 4, [Enum.KeyCode.B] = 5, [Enum.KeyCode.M] = 6, [Enum.KeyCode.X] = 7,
}
local OK, UNKNOWN, DAMAGED, REFUSED = 0, 1, 2, 3
local KIND = { button = 1, toggle = 2, breaker = 3, rotary = 4, multi = 5, handle = 6 }
local HANDLES = { "KV", "REV", "CRANE" }

local Cab: any
local desk = { typing = false, taken = 0, answer = OK, list = {} :: any }
local digits: { number }? = nil
local down = {} -- [control] = true: pressed by a command
local byHash, order, seen, builtFrom = {}, {}, {}, false :: any
local nextShown = 0

local HASH = 91 -- chosen so that no two controls of any cab meet
local hashes = {}
function Telemetry.Hash(id: string): number
	local h = hashes[id]
	if not h then
		h = 7
		for _, v in { string.byte(id, 1, -1) } do
			h = (h * HASH + v) % 65521
		end
		hashes[id] = h
	end
	return h
end

local NONE = {}
-- the controls of the cab the player sits in
local function lookAtCab()
	-- a Client.Cab without Controls gives the handles only
	local controls = Cab.active and (if Cab.Controls then Cab.Controls() else NONE)
	if controls == builtFrom then
		return
	end
	builtFrom = controls
	table.clear(byHash)
	table.clear(order)
	table.clear(seen)
	table.clear(down)
	if not controls then
		return
	end
	for _, id in HANDLES do
		byHash[Telemetry.Hash(id)] = { id = id, kind = "handle" }
	end
	for _, c in controls do
		local h = Telemetry.Hash(c.id)
		-- two controls of one circuit: the working one goes before a picture
		if KIND[c.kind] and c.kind ~= "handle" and not c.glass and (not byHash[h] or byHash[h].localOnly and not c.localOnly) then
			byHash[h] = c
		end
	end
	for h in byHash do
		table.insert(order, h)
	end
	table.sort(order)
	nextShown = 0
end

local function position(c): number
	local s = Cab.state
	if c.kind == "handle" then
		if c.id == "KV" then
			return num(s and s.kv) + 3
		elseif c.id == "REV" then
			return num(s and s.rev) + 1
		end
		return num(s and s.valve)
	end
	local v = Cab.PosOf(c)
	return if typeof(v) == "number" then v else v and 1 or 0
end

local turn = 0 -- a newer order for the reverser stops the older one
local function handle(id: string, op: number, arg: number): number
	local s = Cab.state
	local step = op == 5 and 1 or op == 6 and -1 or nil
	if id == "KV" then
		if step then
			Cab.Send("kv", step)
		elseif op == 7 then
			Cab.Send("kvset", math.clamp(arg - 3, -3, 3))
		else
			return REFUSED
		end
	elseif id == "CRANE" then
		if step then
			Cab.Send("valvestep", step)
		elseif op == 7 then
			Cab.Send("valve", math.clamp(arg, 1, 5))
		else
			return REFUSED
		end
	elseif step then
		Cab.Send("rev", step)
	elseif op == 7 then
		-- one position at a time, the interlock with the controller stays on the server
		turn += 1
		local mine, to = turn, math.clamp(arg - 1, -1, 1)
		task.spawn(function()
			for _ = 1, 6 do
				s = Cab.state
				if mine ~= turn or not Cab.active or not s or s.rev == to then
					return
				end
				Cab.Send("rev", s.rev < to and 1 or -1)
				task.wait(0.4)
			end
		end)
	else
		return REFUSED
	end
	return OK
end

local function letGo()
	for c in down do
		Cab.Use(c, 1, false)
	end
	table.clear(down)
end

function Telemetry.Do(hash: number, op: number, arg: number): number
	lookAtCab()
	local c = byHash[hash]
	if not c then
		return UNKNOWN
	end
	if c.kind == "handle" then
		return handle(c.id, op, arg)
	end
	if c.kind == "button" then
		if op == 1 or op == 3 then
			if not down[c] then
				down[c] = true
				Cab.Use(c, 1, true)
			end
		elseif op == 0 or op == 2 then
			if down[c] then
				down[c] = nil
				Cab.Use(c, 1, false)
			end
		else
			return REFUSED
		end
		return OK
	end
	if c.kind == "multi" then
		if op == 5 or op == 6 then
			Cab.Use(c, op == 5 and 1 or -1, true)
		elseif op == 7 or op == 2 or op == 3 then
			local to = op == 7 and arg or op == 3 and 1 or 0
			for _ = 1, 32 do
				local at = position(c)
				if at == to then
					break
				end
				Cab.Use(c, at < to and 1 or -1, true)
				if position(c) == at then
					return REFUSED
				end
			end
		elseif op == 0 then
			Cab.Use(c, 1, false) -- a sprung position falls back
		else
			return REFUSED
		end
		return OK
	end
	local want = op == 1 or op == 3 or op == 7 and arg > 0
	if op == 4 or want ~= (position(c) > 0) and op ~= 5 and op ~= 6 then
		Cab.Use(c, 1, true)
		Cab.Use(c, 1, false)
	end
	return (op == 5 or op == 6) and REFUSED or OK
end

local function onKey(input: InputObject)
	if input.UserInputType ~= Enum.UserInputType.Keyboard then
		return
	end
	if input.KeyCode == START then
		digits = {}
		return
	end
	local d = DIGIT[input.KeyCode]
	local list = digits
	if not list then
		return
	end
	if not d then
		return -- the player's own key
	end
	table.insert(list, d)
	if #list < 10 then
		return
	end
	digits = nil
	if not Cab.active or Cab.typing() then
		return
	end
	local b = buffer.create(8)
	local n = 0
	for i = 1, 8 do
		buffer.writeu8(b, i - 1, list[i])
		if i <= 6 then
			n = n * 8 + list[i]
		end
	end
	if bit32.band(Telemetry.Crc(b, 8), 63) ~= list[9] * 8 + list[10] then
		desk.answer = DAMAGED
	else
		desk.answer = Telemetry.Do(n // 4, list[7], n % 4 * 8 + list[8])
	end
	desk.taken += 1
end

-- two controls a frame: first those that have moved, then the next ones of the round
local function choose()
	lookAtCab()
	desk.typing = Cab.typing()
	desk.list = {}
	if not Cab.active then
		return
	end
	local taken = {}
	local function add(h: number, p: number)
		taken[h] = true
		seen[h] = p
		table.insert(desk.list, { h, KIND[byHash[h].kind], p })
	end
	for _, h in order do
		local p = position(byHash[h])
		if seen[h] ~= nil and seen[h] ~= p and #desk.list < 2 then
			add(h, p)
		end
	end
	for _ = 1, #order do
		if #desk.list == 2 then
			break
		end
		nextShown = nextShown % #order + 1
		local h = order[nextShown]
		if not taken[h] then
			add(h, position(byHash[h]))
		end
	end
end

-- Drawing ------------------------------------------------------------------------------
-- corners: 1 bottom right, 2 bottom left (above the arrow button), 3 middle right (the player list of Roblox lies at the top right), 4 top left
local CORNERS = {
	{ Vector2.new(1, 1), UDim2.new(1, -16, 1, -16) },
	{ Vector2.new(0, 1), UDim2.new(0, 16, 1, -44) },
	{ Vector2.new(1, 0.5), UDim2.new(1, -16, 0.5, 0) },
	{ Vector2.new(0, 0), UDim2.new(0, 16, 0, 16) },
}
Telemetry.CORNER_NAMES = { "Справа внизу", "Слева внизу", "Справа посередине", "Слева вверху" }
Telemetry.test = false -- not kept between visits

local gui: ScreenGui?
local cells: { Frame } = {}
local shown: { boolean } = {}
local loop: RBXScriptConnection?
local keys: { RBXScriptConnection } = {}
local counter = 0

local function hide()
	if loop then
		loop:Disconnect()
		loop = nil
	end
	for _, c in keys do
		c:Disconnect()
	end
	table.clear(keys)
	if Cab then
		letGo()
	end
	if gui then
		gui:Destroy()
		gui = nil
	end
	table.clear(cells)
	table.clear(shown)
end

local function draw(b: buffer)
	local n = 0
	for i = 0, BYTES - 1 do
		local v = buffer.readu8(b, i)
		for bit = 7, 0, -1 do
			n += 1
			local on = bit32.band(v, bit32.lshift(1, bit)) ~= 0
			if shown[n] ~= on then
				shown[n] = on
				cells[n].BackgroundColor3 = on and Color3.new(1, 1, 1) or Color3.new(0, 0, 0)
			end
		end
	end
end

local function show()
	hide()
	local v = Settings.values
	local px = math.clamp(math.floor(num(v.telemetryCell)), 3, 12)
	local corner = CORNERS[v.telemetryCorner] or CORNERS[1]
	local g = Instance.new("ScreenGui")
	g.Name = "MetroTelemetry"
	g.ResetOnSpawn = false
	g.DisplayOrder = 1000
	local frame = Instance.new("Frame")
	frame.Name = "Strip"
	frame.AnchorPoint = corner[1]
	frame.Position = corner[2]
	frame.Size = UDim2.fromOffset((COLS + 2) * px, (ROWS + 2) * px)
	frame.BackgroundColor3 = Color3.fromRGB(255, 0, 255)
	frame.BorderSizePixel = 0
	frame.Parent = g
	for y = 1, ROWS do
		for x = 1, COLS do
			local c = Instance.new("Frame")
			c.Position = UDim2.fromOffset(x * px, y * px)
			c.Size = UDim2.fromOffset(px, px)
			c.BackgroundColor3 = Color3.new(0, 0, 0)
			c.BorderSizePixel = 0
			c.Parent = frame
			table.insert(cells, c)
			table.insert(shown, false)
		end
	end
	gui = g
	g.Parent = Players.LocalPlayer:WaitForChild("PlayerGui")
	Cab = require(script.Parent.Cab)
	digits, builtFrom = nil, false
	table.insert(keys, UserInputService.InputBegan:Connect(onKey))
	table.insert(keys, UserInputService.WindowFocusReleased:Connect(letGo))
	local acc = math.huge
	loop = RunService.Heartbeat:Connect(function(dt)
		acc += dt
		if acc < 1 / math.clamp(num(Settings.values.telemetryRate), 1, 30) then
			return
		end
		acc = 0
		counter = (counter + 1) % 256
		local s
		if Telemetry.test then
			s = Telemetry.Pattern(os.clock())
		else
			s = Cab.active and Cab.state or nil
		end
		choose()
		draw(Telemetry.Encode(s, counter, Telemetry.test, desk))
	end)
end

local function refresh()
	if Settings.values.telemetry then
		show()
	else
		hide()
	end
end

-- The window of the settings -----------------------------------------------------------
function Telemetry.Init(SettingsMenu)
	local ui = SettingsMenu.ui
	local w = SettingsMenu.AddWindow("Telemetry", "Пульт / телеметрия")
	local X = 200
	local texts = {}
	local function line(order: number, name: string)
		local f = ui.row(w, order)
		ui.label(f, name, UDim2.new(0, X - 6, 1, 0))
		return f
	end
	local function toggle(order: number, name: string, get, flip)
		local b = ui.button(line(order, name), "", UDim2.new(1, -X, 1, 0), flip)
		b.Position = UDim2.fromOffset(X, 0)
		table.insert(texts, function()
			b.Text = get()
		end)
	end
	local function stepper(order: number, name: string, key: string, list: { number }, unit: string)
		local f = line(order, name)
		local function change(d: number)
			local at = table.find(list, Settings.values[key]) or 1
			Settings.Set(key, list[math.clamp(at + d, 1, #list)])
		end
		local minus = ui.button(f, "-", UDim2.fromOffset(26, 26), function()
			change(-1)
		end)
		minus.Position = UDim2.fromOffset(X, 0)
		local value = ui.label(f, "", UDim2.new(1, -X - 60, 1, 0))
		value.Position = UDim2.fromOffset(X + 30, 0)
		value.TextXAlignment = Enum.TextXAlignment.Center
		local plus = ui.button(f, "+", UDim2.fromOffset(26, 26), function()
			change(1)
		end)
		plus.AnchorPoint = Vector2.new(1, 0)
		plus.Position = UDim2.fromScale(1, 0)
		table.insert(texts, function()
			value.Text = Settings.values[key] .. unit
		end)
	end
	local function update()
		for _, fn in texts do
			fn()
		end
	end
	toggle(1, "Полоска на экране", function()
		return Settings.values.telemetry and "Вкл" or "Выкл"
	end, function()
		Settings.Set("telemetry", not Settings.values.telemetry)
	end)
	toggle(2, "Угол экрана", function()
		return Telemetry.CORNER_NAMES[Settings.values.telemetryCorner] or Telemetry.CORNER_NAMES[1]
	end, function()
		Settings.Set("telemetryCorner", Settings.values.telemetryCorner % #CORNERS + 1)
	end)
	stepper(3, "Размер клетки", "telemetryCell", { 3, 4, 5, 6, 8, 10 }, " px")
	stepper(4, "Обновлений в секунду", "telemetryRate", { 5, 10, 15, 20, 30 }, "")
	toggle(5, "Проверочный сигнал", function()
		return Telemetry.test and "Вкл" or "Выкл"
	end, function()
		Telemetry.test = not Telemetry.test
		update()
	end)
	local hint = ui.label(w, "Полоску читает программа MetroPult на этом компьютере и передаёт данные на Arduino или ESP32. Не закрывайте полоску окнами.", UDim2.new(1, 0, 0, 0), 6)
	hint.TextSize = 14
	hint.TextWrapped = true
	hint.TextTruncate = Enum.TextTruncate.None
	hint.AutomaticSize = Enum.AutomaticSize.Y
	ui.button(w, "К настройкам", UDim2.new(1, 0, 0, 28), function()
		SettingsMenu.Toggle()
	end, 7)
	update()
	Settings.OnChanged(function(key)
		if string.sub(key, 1, 9) == "telemetry" then
			update()
			if key ~= "telemetryRate" then
				refresh()
			end
		end
	end)
	refresh()
end

return Telemetry
