window.gameKits = [
  {
    name: "Minecraft",
    formats: ["minecraft-story"],
    example: "a-chicken-built-a-road-clean",
    context:
      "A Chicken Built a Road · Clean edit. Compare the timing of the narration with the moments when the path changes. The clean picture keeps caption cues editable.",
    skills: ["video-capture", "video-voice", "video-edit"],
    skill: "video-studio-minecraft",
    description:
      "Stage a physical experiment and show what changes through real client footage.",
    tools: ["Pumpkin", "Java client", "FFmpeg", "vertical_edit.py"],
    references: [
      "tools/minecraft-production/README.md",
      "tools/minecraft-production/board_rehearsal.py",
      "tools/minecraft-production/record_chicken.py",
    ],
    prompt:
      "Make an original Minecraft film about [topic]. Show the setup, one surprising change and its consequence in continuous motion. Deliver an editable cut, separate overlays and a cover.",
  },
  {
    name: "Roblox",
    formats: ["in-this-town-roblox", "roblox-visual-story"],
    example: "the-third-knock-hd-master-master",
    context:
      "The Third Knock · Archived attempt. The production log records a 720 × 1280 Studio camera crop enlarged for delivery. Check whether the cast, acting and location read as Roblox before extending a new scene.",
    skills: ["video-capture", "video-voice", "video-edit"],
    skill: "video-studio-roblox",
    description:
      "Direct an original cast in an editable Roblox Studio set with scripted camera takes.",
    tools: ["Roblox Studio", "Rojo", "CinematicTake", "FFmpeg"],
    references: [
      "tools/roblox-production/README.md",
      "tools/roblox-production/CINEMATIC-TAKE.md",
      "tools/roblox-production/slate-trim",
    ],
    prompt:
      "Make an original Roblox story about [topic]. Give a character a clear goal and show how a choice changes the outcome. Audition voices against an acted scene. Deliver an editable cut, separate overlays and a cover.",
  },
];
