-- Run with the standalone Luau CLI from this directory.
local CinematicTake = require("./CinematicTake")

local vectorMetatable = {}
local function vector(x, y, z)
    return setmetatable({ X = x, Y = y, Z = z }, vectorMetatable)
end
vectorMetatable.__add = function(a, b)
    return vector(a.X + b.X, a.Y + b.Y, a.Z + b.Z)
end
vectorMetatable.__index = {
    Lerp = function(a, b, t)
        return vector(a.X + (b.X - a.X) * t, a.Y + (b.Y - a.Y) * t, a.Z + (b.Z - a.Z) * t)
    end,
}

local now = 100
local render
local keyPressed
local playerGui = {}
local frames = {}
local camera = { ViewportSize = vector(1600, 904, 0) }
local services = {
    RunService = {
        BindToRenderStep = function(_, _, _, callback)
            render = callback
        end,
    },
    UserInputService = {
        InputBegan = { Connect = function(_, callback) keyPressed = callback end },
    },
    Players = { LocalPlayer = { WaitForChild = function() return playerGui end } },
    StarterGui = { SetCoreGuiEnabled = function() end },
}
local runtime = getfenv(CinematicTake.mount)
runtime.game = { GetService = function(_, name) return services[name] end }
runtime.workspace = { CurrentCamera = camera, GetServerTimeNow = function() return now end }
runtime.Instance = {
    new = function(class)
        local instance = { Visible = true }
        if class == "Frame" then table.insert(frames, instance) end
        return instance
    end,
}
runtime.Color3 = { fromRGB = vector, new = function() return vector(0, 0, 0) end }
runtime.UDim2 = {
    fromScale = function(x, y) return { x = x, y = y } end,
    fromOffset = function(x, y) return { x = x, y = y } end,
}
runtime.Enum = {
    CoreGuiType = { All = "All" }, ScreenInsets = { None = "None" },
    KeyCode = { P = "P", R = "R" }, RenderPriority = { Camera = { Value = 200 } },
    CameraType = { Scriptable = "Scriptable" }, FieldOfViewMode = { Vertical = "Vertical" },
}
runtime.Vector3 = { zero = vector(0, 0, 0) }
runtime.CFrame = { lookAt = function(eye, target) return { eye = eye, target = target } end, new = function(at) return at end }
runtime.typeof = function(value)
    return getmetatable(value) == vectorMetatable and "Vector3" or type(value)
end

local function shot(endsAt, eyeX, fov)
    return {
        endsAt = endsAt,
        eyeFrom = vector(eyeX, 0, 0), eyeTo = vector(eyeX + 16, 0, 0),
        targetFrom = vector(eyeX, 0, -1), targetTo = vector(eyeX + 32, 0, -1),
        verticalFov = fov,
    }
end
local function reject(shots)
    assert(not pcall(CinematicTake.mount, shots, function() end), "Invalid shots must fail before binding")
end
reject({})
reject({ shot(0, 0, 45) })
reject({ shot(2, 0, 45), shot(2, 1, 50) })
reject({ shot(2, 0, 45), shot(1, 1, 50) })
reject({ shot(math.huge, 0, 45) })
reject({ shot(2, 0, 121) })

local poseTime, poseIndex, poseAlpha
local poseFails = false
CinematicTake.mount({ shot(2, 0, 45), shot(5, 50, 50) }, function(t, index, alpha)
    assert(not poseFails, "Injected actor pose failure")
    poseTime, poseIndex, poseAlpha = t, index, alpha
    return vector(0, 3, 0)
end)
local cover, marker, cyan = table.unpack(frames)

local function renderAt(at)
    now = at
    render()
end
local function opaqueSlate()
    assert(cover.Visible and cover.BackgroundTransparency == 0, "Pre-roll must conceal the whole scene")
    assert(cover.Size.x == 1 and cover.Size.y == 1)
    assert(marker.Parent == cover and marker.Visible and cyan.Parent == marker)
end

renderAt(100)
opaqueSlate()
assert(poseTime == 0)
assert(marker.Position.x == 548 + 504 * 0.02 and marker.Position.y == 4 + 896 * 0.02)
assert(marker.Size.x == 504 * 0.12 and marker.Size.y == 896 * 0.06)

keyPressed({ KeyCode = "P" }, true)
renderAt(101)
opaqueSlate()
keyPressed({ KeyCode = "P" }, false)
assert(cover.Visible and marker.Visible, "P must leave the slate up until a picture can render")
poseFails = true
now = 102
assert(not pcall(render))
opaqueSlate()
poseFails = false
renderAt(103.25) -- Long delay after the key and an unsuccessful first render.
assert(not cover.Visible and not marker.Visible)
assert(poseTime == 0 and poseIndex == 1 and poseAlpha == 0, "First clear frame must be scene time zero")
assert(camera.CFrame.eye.X == 0 and camera.CFrame.eye.Y == 3 and camera.FieldOfView == 45)

renderAt(103.75)
assert(poseTime == 0.5 and poseAlpha == 0.15625 and camera.CFrame.eye.X == 2.5)
renderAt(105.234375)
assert(poseIndex == 1 and camera.FieldOfView == 45)
renderAt(105.25)
assert(poseTime == 2 and poseIndex == 2 and poseAlpha == 0, "Exact boundary must cut to next shot")
assert(camera.CFrame.eye.X == 50 and camera.FieldOfView == 50)
renderAt(108.25)
assert(poseTime == 5 and poseIndex == 2 and poseAlpha == 1)
assert(cover.Visible and cover.BackgroundColor3.X == 0 and not marker.Visible)

keyPressed({ KeyCode = "R" }, false)
renderAt(109)
opaqueSlate()
assert(poseTime == 0)
keyPressed({ KeyCode = "P" }, false)
renderAt(110)
assert(not cover.Visible and poseTime == 0)
renderAt(111)
keyPressed({ KeyCode = "P" }, false)
renderAt(112)
assert(not cover.Visible and poseTime == 0, "P must restart a rehearsal from zero")
print("CinematicTake render, slate, timing, and shot boundary checks passed")

for _, invalidSpeed in { false, "slow", 0, -1, math.huge, 0/0, 1.01 } do
    assert(not pcall(CinematicTake.mount, { shot(2, 0, 45) }, function() end,
        { playbackSpeed = invalidSpeed }), "Invalid playback speed must be rejected")
end

local firstFrame = #frames + 1
CinematicTake.mount({ shot(2, 0, 45), shot(5, 50, 50) }, function(t, index)
    poseTime, poseIndex = t, index
end, { playbackSpeed = 1/3 })
local slowCover = frames[firstFrame]
keyPressed({ KeyCode = "P" }, false)
renderAt(1000)
assert(not slowCover.Visible and poseTime == 0)
renderAt(1003)
assert(poseTime == 1 and poseIndex == 1 and camera.CFrame.eye.X == 8)
renderAt(1006)
assert(poseTime == 2 and poseIndex == 2 and camera.CFrame.eye.X == 50)
renderAt(1015)
assert(poseTime == 5 and slowCover.Visible, "Slow capture must end at the scaled duration")
keyPressed({ KeyCode = "P" }, false)
renderAt(1016)
assert(not slowCover.Visible and poseTime == 0)
print("CinematicTake slow capture timing and validation passed")

local scheduled, delaySeconds
runtime.task = {
    delay = function(seconds, callback)
        scheduled, delaySeconds = callback, seconds
    end,
}
CinematicTake.mount({ shot(3, 0, 45) }, function(t)
    poseTime = t
end, { playbackSpeed = 0.5, rollAfterSeconds = 8 })
assert(delaySeconds == 8, "The real slate hold must be independent of the scene clock")
scheduled()
renderAt(1040)
renderAt(1042)
assert(poseTime == 1)
CinematicTake.mount({ shot(3, 0, 45) }, function(t)
    poseTime = t
end, { playbackSpeed = 0.5, rollAfterSeconds = 8 })
keyPressed({ KeyCode = "R" }, false)
scheduled()
renderAt(1050)
renderAt(1052)
assert(poseTime == 0, "A cancelled slow roll must stay on the slate")
print("CinematicTake automatic slow roll and cancellation passed")
