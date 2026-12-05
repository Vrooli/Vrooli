-- Original short. Use Studio Play (F5) to run the take.
local lighting = game:GetService("Lighting")
local run = game:GetService("RunService")
local player = game:GetService("Players").LocalPlayer
local town = Instance.new("Folder")
town.Name = "FootstepTown"
town.Parent = workspace

local function part(parent, name, size, position, color)
    local p = Instance.new("Part")
    p.Name = name
    p.Anchored = true
    p.Size = size
    p.Position = position
    p.Color = Color3.fromHex(color)
    p.TopSurface = Enum.SurfaceType.Smooth
    p.BottomSurface = Enum.SurfaceType.Smooth
    p.Parent = parent
    return p
end

lighting.ClockTime = 19.1
lighting.Brightness = 1.5
lighting.Ambient = Color3.fromHex("666487")
part(town, "Ground", Vector3.new(110, 1, 110), Vector3.new(0, -1, 0), "394554")
part(town, "Street", Vector3.new(11, 0.4, 70), Vector3.new(0, -0.4, 0), "323442")
local lamps = {}
local doors = {}
for i = 1, 6 do
    local z = (i - 3) * 9
    for _, side in ipairs({-1, 1}) do
        local x = side * 12
        local height = 6 + i % 3 * 2
        local center = Vector3.new(x, height / 2 - 0.5, z)
        part(town, "House", Vector3.new(9, height, 8), center, side == 1 and "97576b" or "4a697f")
        part(town, "Roof", Vector3.new(9.6, 0.7, 8.6), center + Vector3.new(0, height / 2, 0), "262737")
        local hinge = Vector3.new(side * 7.38, 1.05, z - 0.8)
        local door = part(town, "Front door", Vector3.new(0.24, 3.1, 1.6),
            hinge + Vector3.new(0, 0, 0.8), "523d53")
        table.insert(doors, { part = door, hinge = hinge, side = side })
        for step = -1, 1 do
            part(town, "Lit window", Vector3.new(0.15, 1.4, 1.4),
                Vector3.new(side * 7.48, height - 2.4, z + step * 2), "e9a971")
        end
    end
    part(town, "Lamppost", Vector3.new(0.3, 5, 0.3), Vector3.new(-6, 2.1, z), "252739")
    local bulb = part(town, "Lamp", Vector3.new(1.3, 0.42, 0.8), Vector3.new(-5.7, 4.65, z), "4b4854")
    local glow = Instance.new("PointLight")
    glow.Color = Color3.fromHex("ffc17b")
    glow.Range = 16
    glow.Parent = bulb
    lamps[i] = {bulb = bulb, glow = glow, z = z}
end

local function actor(name, shirt)
    local model = Instance.new("Model")
    model.Name = name
    model.Parent = town
    local body = {
        { "Torso", Vector3.new(1.6, 1.55, 0.8), Vector3.new(0, 2.3, 0), shirt, 0 },
        { "Head", Vector3.new(1.1, 1.1, 1.05), Vector3.new(0, 3.68, 0), "ecac7d", 0 },
        { "Left arm", Vector3.new(0.52, 1.55, 0.62), Vector3.new(-1.11, 2.45, 0), shirt, -1 },
        { "Right arm", Vector3.new(0.52, 1.55, 0.62), Vector3.new(1.11, 2.45, 0), shirt, 1 },
        { "Left leg", Vector3.new(0.7, 1.55, 0.7), Vector3.new(-0.43, 0.73, 0), "28304b", 1 },
        { "Right leg", Vector3.new(0.7, 1.55, 0.7), Vector3.new(0.43, 0.73, 0), "28304b", -1 },
        { "Left eye", Vector3.new(0.13, 0.16, 0.05), Vector3.new(-0.22, 3.8, -0.54), "221e2c", 0 },
        { "Right eye", Vector3.new(0.13, 0.16, 0.05), Vector3.new(0.22, 3.8, -0.54), "221e2c", 0 },
    }
    for _, limb in ipairs(body) do
        limb[6] = part(model, limb[1], limb[2], limb[3], limb[4])
    end
    return function(origin, heading, stride)
        local base = CFrame.new(origin) * CFrame.Angles(0, heading, 0)
        for _, limb in ipairs(body) do
            local angle = stride * limb[5]
            limb[6].CFrame = base * CFrame.new(limb[3] + Vector3.new(0, 0.52, 0))
                * CFrame.Angles(angle, 0, 0) * CFrame.new(0, -0.52, 0)
        end
    end
end

local runner = actor("Milo", "eaa241")
local neighbor = actor("Neighbor", "4dbbaa")
local residents = {}
for i, color in ipairs({ "b76cae", "718bdb", "e18671", "89a663" }) do
    residents[i] = actor("Resident " .. i, color)
end
local gui = Instance.new("ScreenGui")
gui.Name = "TownCaptions"
gui.IgnoreGuiInset = true
gui.ResetOnSpawn = false
gui.Parent = player:WaitForChild("PlayerGui")
local caption = Instance.new("TextLabel")
caption.AnchorPoint = Vector2.new(0.5, 1)
caption.Position = UDim2.fromScale(0.5, 0.89)
caption.Size = UDim2.fromScale(0.78, 0.14)
caption.BackgroundTransparency = 1
caption.TextColor3 = Color3.fromHex("fff2cf")
caption.TextStrokeTransparency = 0
caption.Font = Enum.Font.GothamBlack
caption.TextScaled = true
caption.TextWrapped = true
caption.Parent = gui

local shots = {
    { 0, "IN THIS TOWN,\nSTREETLIGHTS RUN ON FOOTSTEPS." },
    { 4, "EVERY NIGHT, MILO RUNS THE WHOLE STREET." },
    { 8, "TONIGHT, HIS LEGS QUIT FIRST." },
    { 12, "SO HIS NEIGHBOR TAKES ONE STEP." },
    { 16, "THEN EVERY DOOR OPENS." },
    { 20, "MILO WALKS HOME IN THE LIGHT." },
}

local camera = workspace.CurrentCamera
camera.CameraType = Enum.CameraType.Scriptable
camera.FieldOfView = 49
local started = os.clock()
run:BindToRenderStep("FootstepTown", Enum.RenderPriority.Camera.Value + 1, function()
    local t = math.min(os.clock() - started, 24)
    local shot = 1
    for i = 2, #shots do
        if t < shots[i][1] then break end
        shot = i
    end
    caption.Text = shots[shot][2]
    local z = 15 - math.clamp(t - 2, 0, 6) * 3.2 - math.max(0, t - 20) * 1.5
    local lead = Vector3.new(0, 0, z)
    local moving = t > 2 and t < 8 or t > 20
    runner(lead, t >= 8 and t < 20 and -0.6 or 0, moving and math.sin(t * 13) * 0.68 or 0)
    local step = math.clamp((t - 12) / 2, 0, 1)
    local support = Vector3.new(6 - step * 4, 0, -7 - math.max(0, t - 20) * 1.5)
    neighbor(support, math.pi / 2, step > 0 and step < 1 and math.sin(t * 11) * 0.48 or 0)
    for i, pose in ipairs(residents) do
        local side = i % 2 == 0 and -1 or 1
        local elapsed = math.max(0, t - 16.6 - i * 0.18)
        local walk = math.min(elapsed * 2.5, 4)
        local position = Vector3.new(side * (8.2 - walk), 0, (math.floor((i - 1) / 2) - 1) * 9)
        pose(position, side * math.pi / 2, walk > 0 and walk < 4 and math.sin(t * 11) * 0.44 or 0)
    end
    for i, door in ipairs(doors) do
        local opened = math.clamp((t - 16 - i * 0.12) * 2, 0, 1)
        door.part.CFrame = CFrame.new(door.hinge)
            * CFrame.Angles(0, -door.side * opened * 1.25, 0) * CFrame.new(0, 0, 0.8)
    end
    for i, lamp in ipairs(lamps) do
        local lit = t < 8 and math.abs(z - lamp.z) < 9 or t >= 14 + i * 0.45
        lamp.glow.Brightness = lit and 3 or 0
        lamp.bulb.Material = lit and Enum.Material.Neon or Enum.Material.SmoothPlastic
        lamp.bulb.Color = Color3.fromHex(lit and "ffc17b" or "4b4854")
    end
    local target = (shot == 4 and support or lead) + Vector3.new(0, 2.2, 0)
    local offset = ({
        Vector3.new(7, 8, -16), Vector3.new(-4, 1.7, -9),
        Vector3.new(3.5, 0.9, -6), Vector3.new(-4, 1.8, -8),
        Vector3.new(5, 7, 14), Vector3.new(4, 2.5, -10),
    })[shot]
    camera.CFrame = CFrame.lookAt(target + offset, target)
    camera.Focus = CFrame.new(target)
end)
