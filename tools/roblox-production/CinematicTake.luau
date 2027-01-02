local CinematicTake = {}

function CinematicTake.smoothstep(t)
    return t * t * (3 - 2 * t)
end

local function validateShots(shots)
    assert(#shots > 0, "A take needs at least one shot")
    local boundary = 0
    for index = 1, #shots do
        local shot = shots[index]
        assert(type(shot) == "table", "Shot " .. index .. " must be a table")
        assert(type(shot.endsAt) == "number" and shot.endsAt > boundary and shot.endsAt < math.huge,
            "Shot " .. index .. " needs a finite endsAt greater than the previous boundary")
        assert(typeof(shot.eyeFrom) == "Vector3" and typeof(shot.eyeTo) == "Vector3"
            and typeof(shot.targetFrom) == "Vector3" and typeof(shot.targetTo) == "Vector3",
            "Shot " .. index .. " needs four Vector3 camera keyframes")
        assert(type(shot.verticalFov) == "number" and shot.verticalFov >= 1 and shot.verticalFov <= 120,
            "Shot " .. index .. " needs a verticalFov between 1 and 120")
        boundary = shot.endsAt
    end
    return boundary
end

local function sampleShot(shots, time)
    local beginsAt = 0
    for index, shot in ipairs(shots) do
        if time < shot.endsAt or index == #shots then
            local fraction = math.clamp((time - beginsAt) / (shot.endsAt - beginsAt), 0, 1)
            return shot, index, CinematicTake.smoothstep(fraction)
        end
        beginsAt = shot.endsAt
    end
end

local function frame(parent, color)
    local overlay = Instance.new("Frame")
    overlay.BackgroundColor3 = color
    overlay.BackgroundTransparency = 0
    overlay.BorderSizePixel = 0
    overlay.Parent = parent
    return overlay
end

local function positionMarker(marker, viewport, isPortrait)
    -- Match record's even-pixel crop within the Studio Play viewport.
    local width, height = viewport.X, viewport.Y
    local cropWidth, cropHeight = width - width % 2, height - height % 2
    local x, y = 0, 0
    if isPortrait then
        local units = math.floor(math.min(width / 18, height / 32))
        cropWidth, cropHeight = units * 18, units * 32
        x = math.floor((width - cropWidth) / 2)
        y = math.floor((height - cropHeight) / 2)
    end
    marker.Position = UDim2.fromOffset(x + cropWidth * 0.02, y + cropHeight * 0.02)
    marker.Size = UDim2.fromOffset(cropWidth * 0.12, cropHeight * 0.06)
end

-- pose(sceneSeconds, shotIndex, easedFraction) can return a Vector3 camera offset.
function CinematicTake.mount(shots, pose, options)
    local duration = validateShots(shots)
    assert(type(pose) == "function", "A take needs a pose callback")
    options = options or {}
    local speed = options.playbackSpeed
    if speed == nil then speed = 1 end
    assert(type(speed) == "number" and speed > 0 and speed <= 1,
        "Capture playback speed must be greater than zero and at most one")
    local isPortrait = options.portrait ~= false
    local rollAfter = options.rollAfterSeconds
    assert(rollAfter == nil or (type(rollAfter) == "number" and rollAfter >= 0.5 and rollAfter < math.huge),
        "Automatic roll needs a finite slate hold of at least half a second")
    local run = game:GetService("RunService")
    local input = game:GetService("UserInputService")
    local playerGui = game:GetService("Players").LocalPlayer:WaitForChild("PlayerGui")
    local starterGui = game:GetService("StarterGui")
    pcall(function()
        starterGui:SetCoreGuiEnabled(Enum.CoreGuiType.All, false)
    end)

    local gui = Instance.new("ScreenGui")
    gui.Name = "CinematicTake"
    gui.ResetOnSpawn = false
    gui.IgnoreGuiInset = true
    gui.ScreenInsets = Enum.ScreenInsets.None
    gui.DisplayOrder = 1000

    local slateColor = Color3.fromRGB(10, 12, 20)
    local black = Color3.new()
    local cover = frame(gui, slateColor)
    cover.Size = UDim2.fromScale(1, 1)
    local marker = frame(cover, Color3.fromRGB(255, 0, 255))
    local cyan = frame(marker, Color3.fromRGB(0, 255, 255))
    cyan.Size = UDim2.fromScale(0.5, 1)
    cyan.Position = UDim2.fromScale(0.5, 0)
    gui.Parent = playerGui

    local startPending = false
    local automaticRoll = rollAfter ~= nil
    if automaticRoll then
        task.delay(rollAfter, function()
            if automaticRoll then
                automaticRoll = false
                startPending = true
            end
        end)
    end
    local startedAt
    local viewport
    input.InputBegan:Connect(function(key, processed)
        if processed then
            return
        end
        if key.KeyCode == Enum.KeyCode.P then
            automaticRoll = false
            startPending = true
        elseif key.KeyCode == Enum.KeyCode.R then
            automaticRoll = false
            startPending = false
            startedAt = nil
        end
    end)

    run:BindToRenderStep("CinematicTake", Enum.RenderPriority.Camera.Value + 10, function()
        local camera = workspace.CurrentCamera
        if not camera then
            return
        end
        if viewport ~= camera.ViewportSize then
            viewport = camera.ViewportSize
            positionMarker(marker, viewport, isPortrait)
        end

        local now = workspace:GetServerTimeNow()
        local waiting = startedAt == nil and not startPending
        local elapsed = startedAt and (now - startedAt) * speed or 0
        local time = startPending and 0 or math.clamp(elapsed, 0, duration)
        local ended = not waiting and not startPending and elapsed >= duration
        local shot, index, alpha = sampleShot(shots, time)
        local offset = pose(time, index, alpha) or Vector3.zero
        local eye = shot.eyeFrom:Lerp(shot.eyeTo, alpha) + offset
        local target = shot.targetFrom:Lerp(shot.targetTo, alpha)

        camera.CameraType = Enum.CameraType.Scriptable
        camera.FieldOfViewMode = Enum.FieldOfViewMode.Vertical
        camera.FieldOfView = shot.verticalFov
        camera.CFrame = CFrame.lookAt(eye, target)
        camera.Focus = CFrame.new(target)

        -- The first rendered picture commits the clock and clears the whole slate.
        if startPending then
            startedAt = now
            startPending = false
        end
        cover.BackgroundColor3 = ended and black or slateColor
        cover.Visible = waiting or ended
        marker.Visible = waiting
    end)
end

return CinematicTake
