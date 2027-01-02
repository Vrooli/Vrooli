/* exported design, initialRequest */
const design = {
  "version": 1,
  "presets": [
    {
      "name": "Field guide",
      "reason": "A printed walking journal",
      "values": {
        "flow": "guide",
        "sort": "original",
        "nav": "tabs",
        "style": "print",
        "palette": "pine",
        "finish": "natural",
        "font": "book",
        "weight": "bold",
        "scale": "large",
        "space": "standard",
        "art": "litho",
        "sun": "right",
        "depth": "four",
        "tone": "guide",
        "metric": "km",
        "chart": "profile",
        "motion": "wipe",
        "speed": "mid",
        "action": "both",
        "rhythm": "sequence"
      }
    },
    {
      "name": "Trail index",
      "reason": "Compare distance first",
      "values": {
        "flow": "index",
        "sort": "length",
        "nav": "tabs",
        "style": "swiss",
        "palette": "mono",
        "finish": "grid",
        "font": "human",
        "weight": "heavy",
        "scale": "small",
        "space": "tight",
        "art": "lines",
        "sun": "left",
        "depth": "six",
        "tone": "terse",
        "metric": "climb",
        "chart": "bars",
        "motion": "fade",
        "speed": "fast",
        "action": "text",
        "rhythm": "together"
      }
    },
    {
      "name": "Lake atlas",
      "reason": "Browse by landscape",
      "values": {
        "flow": "atlas",
        "sort": "height",
        "nav": "numbers",
        "style": "bau",
        "palette": "night",
        "finish": "natural",
        "font": "grotesk",
        "weight": "heavy",
        "scale": "poster",
        "space": "standard",
        "art": "litho",
        "sun": "center",
        "depth": "four",
        "tone": "story",
        "metric": "duration",
        "chart": "text",
        "motion": "wipe",
        "speed": "slow",
        "action": "icon",
        "rhythm": "sequence"
      }
    }
  ],
  "groups": [
    {
      "name": "Product & flow",
      "owner": "design-proposal",
      "source": "templates/design/archetypes.json · Product patterns & flows, list 20",
      "test": "Choose the shortest route, save it, then find it again. Count wrong turns and time to completion.",
      "fields": [
        {
          "id": "flow",
          "label": "Structure",
          "guidance": "What does the visitor see first?",
          "default": "guide",
          "options": [
            {
              "id": "guide",
              "label": "Field guide",
              "value": "lead with a single recommendation, then browse alternatives"
            },
            {
              "id": "index",
              "label": "Route index",
              "value": "compare all distances before opening a trail"
            },
            {
              "id": "atlas",
              "label": "Illustrated atlas",
              "value": "use the landscape as the entry point, with numbered route controls"
            }
          ]
        },
        {
          "id": "sort",
          "label": "Ordering",
          "guidance": "Which trail should lead the list?",
          "default": "original",
          "options": [
            {
              "id": "original",
              "label": "Editor’s picks",
              "value": "curated sequence"
            },
            {
              "id": "length",
              "label": "Shortest first",
              "value": "sort by distance"
            },
            {
              "id": "height",
              "label": "Highest climb",
              "value": "sort by elevation gain"
            }
          ]
        },
        {
          "id": "nav",
          "label": "Finding a trail",
          "guidance": "How should the visitor move between routes?",
          "default": "tabs",
          "options": [
            {
              "id": "tabs",
              "label": "Trail names",
              "value": "explicit choices"
            },
            {
              "id": "step",
              "label": "Previous / next",
              "value": "one route per step",
              "requires": {
                "flow": [
                  "guide",
                  "atlas"
                ]
              }
            },
            {
              "id": "numbers",
              "label": "Numbered stops",
              "value": "numbered index with accessible names"
            }
          ]
        }
      ]
    },
    {
      "name": "Art direction",
      "owner": "experiential-ui-design",
      "source": "templates/design/aesthetics · Aesthetics & fusion, list 12",
      "test": "Hide the brand. Can an independent reviewer identify the intended visual language? Compare against matched professional work at thumbnail and full size.",
      "fields": [
        {
          "id": "style",
          "label": "Visual language",
          "guidance": "Which visual tradition sets the composition?",
          "default": "print",
          "options": [
            {
              "id": "print",
              "label": "Risograph",
              "value": "offset spot inks and fine dot screens",
              "source": "mood-print-looks-risograph"
            },
            {
              "id": "swiss",
              "label": "Swiss modernism",
              "value": "strong grid, flush type and large numerals",
              "source": "historic-movements-swiss-international-typographic-style-1945-1985"
            },
            {
              "id": "bau",
              "label": "Bauhaus",
              "value": "geometric forms and a bold asymmetric axis",
              "source": "historic-movements-bauhaus-1919-1933"
            },
            {
              "id": "neo",
              "label": "Neubrutalism",
              "value": "heavy rules and hard offset shadows",
              "source": "screen-internet-neubrutalism"
            }
          ]
        },
        {
          "id": "palette",
          "label": "Ink & ground",
          "guidance": "Which colors carry text, ground, sky, ridge and sun?",
          "default": "pine",
          "options": [
            {
              "id": "pine",
              "label": "Pine & persimmon",
              "value": [
                "#102f2c",
                "#fff3d9",
                "#f4cc8f",
                "#56877b",
                "#f6532e"
              ]
            },
            {
              "id": "blue",
              "label": "Ultramarine & coral",
              "value": [
                "#122461",
                "#fff7e7",
                "#efcebb",
                "#5277c6",
                "#fa4e3c"
              ]
            },
            {
              "id": "night",
              "label": "Indigo after dark",
              "value": [
                "#f6efd5",
                "#101f36",
                "#384e80",
                "#24385d",
                "#fcba72"
              ]
            },
            {
              "id": "lime",
              "label": "Acid & carbon",
              "value": [
                "#1c2024",
                "#f1f0e8",
                "#d5e88d",
                "#7a8c72",
                "#ff663a"
              ]
            },
            {
              "id": "mono",
              "label": "Graphite & fog",
              "value": [
                "#172433",
                "#f5f5f1",
                "#d4d9dd",
                "#69869a",
                "#faf9e4"
              ]
            }
          ],
          "widget": "swatches"
        },
        {
          "id": "finish",
          "label": "Print surface",
          "guidance": "What texture belongs on the illustration?",
          "default": "dot",
          "options": [
            {
              "id": "dot",
              "label": "Halftone",
              "value": "4 px dot screen",
              "source": "surfaces-materials-finishes-halftone",
              "requires": {
                "style": [
                  "print",
                  "neo",
                  "bau"
                ]
              }
            },
            {
              "id": "grain",
              "label": "Paper tooth",
              "value": "fractal noise at low opacity",
              "source": "surfaces-materials-finishes-paper"
            },
            {
              "id": "grid",
              "label": "Blueprint",
              "value": "22 px technical grid",
              "source": "surfaces-materials-finishes-blueprint-grid",
              "requires": {
                "style": [
                  "swiss",
                  "bau",
                  "neo"
                ]
              }
            },
            {
              "id": "flat",
              "label": "Flat ink",
              "value": "clean color fields",
              "requires": {
                "style": [
                  "swiss",
                  "bau",
                  "neo"
                ]
              }
            },
            {
              "id": "natural",
              "label": "Original surface",
              "value": "Keep the original illustration without a texture overlay",
              "requires": {
                "art": [
                  "litho"
                ]
              }
            }
          ]
        }
      ]
    },
    {
      "name": "Type & space",
      "owner": "experiential-ui-design",
      "source": "packages/design-fonts · Typography, list 04 · UI craft, list 01",
      "test": "At phone width, check that every title fits and route facts remain legible. Compare reading order before scoring style.",
      "fields": [
        {
          "id": "font",
          "label": "Display face",
          "guidance": "What shapes the headline?",
          "default": "book",
          "options": [
            {
              "id": "book",
              "label": "Literata",
              "value": "Literata, Georgia, serif",
              "requires": {
                "style": [
                  "print"
                ]
              }
            },
            {
              "id": "grotesk",
              "label": "Archivo",
              "value": "Archivo, sans-serif"
            },
            {
              "id": "human",
              "label": "Inter",
              "value": "Inter, sans-serif"
            }
          ]
        },
        {
          "id": "weight",
          "label": "Title weight",
          "guidance": "Choose the display weight.",
          "default": "regular",
          "options": [
            {
              "id": "regular",
              "label": "Medium",
              "value": 510
            },
            {
              "id": "bold",
              "label": "Bold",
              "value": 720
            },
            {
              "id": "heavy",
              "label": "Black",
              "value": 890
            }
          ]
        },
        {
          "id": "scale",
          "label": "Title scale",
          "guidance": "Set title size in container units.",
          "default": "small",
          "options": [
            {
              "id": "small",
              "label": "Compact",
              "value": "6cqw"
            },
            {
              "id": "large",
              "label": "Prominent",
              "value": "8cqw"
            },
            {
              "id": "poster",
              "label": "Poster",
              "value": "10cqw"
            }
          ]
        },
        {
          "id": "space",
          "label": "Page margins",
          "guidance": "How much room surrounds the content?",
          "default": "tight",
          "options": [
            {
              "id": "tight",
              "label": "Dense",
              "value": "3cqw"
            },
            {
              "id": "standard",
              "label": "Balanced",
              "value": "5cqw"
            },
            {
              "id": "wide",
              "label": "Generous",
              "value": "7cqw"
            }
          ]
        }
      ]
    },
    {
      "name": "Image making",
      "owner": "Image Tools and local SVG renderers",
      "source": "image-tools ai generate · Design intelligence lists 07 and 13",
      "test": "Check the crop at phone and desktop widths. Verify that the subject remains recognizable. No claims of geographic accuracy.",
      "fields": [
        {
          "id": "art",
          "label": "Illustration route",
          "guidance": "Choose an illustration method. Generated plates use their own colors, light and depth. Procedural scenes inherit the display palette.",
          "default": "ridge",
          "options": [
            {
              "id": "ridge",
              "label": "Layered peaks",
              "value": "vector cut paper with offset ridges"
            },
            {
              "id": "lake",
              "label": "Lake reflection",
              "value": "mirrored paths and ripples"
            },
            {
              "id": "lines",
              "label": "Topographic study",
              "value": "procedural elevation contours",
              "source": "surfaces-materials-finishes-contour-lines"
            },
            {
              "id": "litho",
              "label": "Alpine lithograph",
              "value": "Local FLUX.2 klein 4B · three illustrated plates",
              "source": "image-tools · seeds 552–554 · artwork fixed at generation"
            }
          ]
        },
        {
          "id": "sun",
          "label": "Sun placement",
          "guidance": "Where is the focal point?",
          "default": "left",
          "options": [
            {
              "id": "left",
              "label": "Left third",
              "value": 200
            },
            {
              "id": "right",
              "label": "Right third",
              "value": 465
            },
            {
              "id": "center",
              "label": "Centered",
              "value": 336
            }
          ],
          "when": {
            "art": [
              "ridge",
              "lake",
              "lines"
            ]
          }
        },
        {
          "id": "depth",
          "label": "Depth",
          "guidance": "How many visible landscape layers?",
          "default": "two",
          "options": [
            {
              "id": "two",
              "label": "Two planes",
              "value": 2
            },
            {
              "id": "four",
              "label": "Four planes",
              "value": 4
            },
            {
              "id": "six",
              "label": "Six planes",
              "value": 6
            }
          ],
          "when": {
            "art": [
              "ridge",
              "lake",
              "lines"
            ]
          }
        }
      ]
    },
    {
      "name": "Words & data",
      "owner": "web-experience-design + dataviz",
      "source": "Product patterns, list 20 · Typography, list 04",
      "test": "Ask a reader to predict effort before selecting. Verify every claim against the source. This specimen uses invented trail data.",
      "fields": [
        {
          "id": "tone",
          "label": "Voice",
          "guidance": "How much atmosphere belongs in the description?",
          "default": "guide",
          "options": [
            {
              "id": "guide",
              "label": "Field notes",
              "value": "specific landmarks"
            },
            {
              "id": "terse",
              "label": "Utility",
              "value": "actionable route facts"
            },
            {
              "id": "story",
              "label": "Travel writing",
              "value": "sensory detail"
            }
          ]
        },
        {
          "id": "metric",
          "label": "Primary fact",
          "guidance": "What drives the decision?",
          "default": "km",
          "options": [
            {
              "id": "km",
              "label": "Distance",
              "value": "kilometres"
            },
            {
              "id": "climb",
              "label": "Ascent",
              "value": "metres gained"
            },
            {
              "id": "duration",
              "label": "Time",
              "value": "minutes walking"
            }
          ]
        },
        {
          "id": "chart",
          "label": "Elevation",
          "guidance": "How much terrain detail is useful?",
          "default": "profile",
          "options": [
            {
              "id": "profile",
              "label": "Filled profile",
              "value": "area chart"
            },
            {
              "id": "bars",
              "label": "Elevation bars",
              "value": "sampled heights"
            },
            {
              "id": "text",
              "label": "Facts only",
              "value": "text alternative"
            }
          ]
        }
      ]
    },
    {
      "name": "Motion & touch",
      "owner": "experiential-ui-design",
      "source": "Carbon Motion · W3C interaction animation and slider pattern · Web Studio motion policy",
      "test": "Switch quickly between trails, interrupt a reveal, then save. Check keyboard, tap-to-seek and reduced motion during playback. The bookmark must never replay the art.",
      "fields": [
        {
          "id": "motion",
          "label": "Transition",
          "guidance": "How does a new trail arrive?",
          "default": "fade",
          "options": [
            {
              "id": "fade",
              "label": "Crossfade",
              "value": "opacity"
            },
            {
              "id": "rise",
              "label": "Lift",
              "value": "translateY(12px)"
            },
            {
              "id": "wipe",
              "label": "Reveal",
              "value": "clip-path inset"
            },
            {
              "id": "none",
              "label": "Instant",
              "value": "no movement"
            }
          ]
        },
        {
          "id": "speed",
          "label": "Duration",
          "guidance": "Set time for a route change.",
          "default": "fast",
          "options": [
            {
              "id": "fast",
              "label": "Quick",
              "value": "160ms"
            },
            {
              "id": "mid",
              "label": "Steady",
              "value": "320ms"
            },
            {
              "id": "slow",
              "label": "Cinematic",
              "value": "650ms"
            }
          ]
        },
        {
          "id": "action",
          "label": "Save control",
          "guidance": "How is state communicated?",
          "default": "text",
          "options": [
            {
              "id": "text",
              "label": "Explicit label",
              "value": "Save trail / Saved"
            },
            {
              "id": "icon",
              "label": "Bookmark",
              "value": "filled marker + accessible name"
            },
            {
              "id": "both",
              "label": "Icon and label",
              "value": "marker with state text"
            }
          ]
        },
        {
          "id": "curve",
          "label": "Easing",
          "guidance": "Choose the shape of acceleration.",
          "default": "settle",
          "options": [
            {
              "id": "settle",
              "label": "Settle",
              "value": "cubic-bezier(.2,.74,.18,1)"
            },
            {
              "id": "glide",
              "label": "Glide",
              "value": "cubic-bezier(.45,0,.2,1)"
            },
            {
              "id": "even",
              "label": "Even",
              "value": "linear"
            }
          ]
        },
        {
          "id": "rhythm",
          "label": "Layer timing",
          "guidance": "Sequence a change or bring all the elements in together.",
          "default": "sequence",
          "options": [
            {
              "id": "sequence",
              "label": "Staggered",
              "value": 65
            },
            {
              "id": "together",
              "label": "Together",
              "value": 0
            },
            {
              "id": "measured",
              "label": "Measured",
              "value": 110
            }
          ]
        },
        {
          "id": "celebrate",
          "label": "Save response",
          "guidance": "Keep feedback anchored to the control.",
          "default": "pulse",
          "options": [
            {
              "id": "pulse",
              "label": "Press and release",
              "value": "scale"
            },
            {
              "id": "stamp",
              "label": "Stamp",
              "value": "stamp"
            },
            {
              "id": "instant",
              "label": "Instant",
              "value": "none"
            }
          ]
        },
        {
          "id": "pace",
          "label": "Profile playback",
          "guidance": "Seconds for a full trail. Direct control stays immediate.",
          "default": "study",
          "options": [
            {
              "id": "study",
              "label": "Study",
              "value": 8
            },
            {
              "id": "quick",
              "label": "Preview",
              "value": 4
            },
            {
              "id": "slow",
              "label": "Linger",
              "value": 15
            }
          ]
        },
        {
          "id": "ambience",
          "label": "Scene effects",
          "guidance": "A short burst of activity, never a perpetual loop.",
          "default": "context",
          "options": [
            {
              "id": "context",
              "label": "Match the landscape",
              "value": "auto"
            },
            {
              "id": "off",
              "label": "Off",
              "value": "off"
            }
          ]
        }
      ]
    }
  ],
  "trails": [
    [
      "Alder Pass",
      8.4,
      490,
      165,
      "Follow the cedar ridge to an open saddle.",
      "A ribbon of copper light crosses the pass."
    ],
    [
      "Mirror Lake",
      4.2,
      120,
      70,
      "Take the east shore to the old boathouse.",
      "Reeds tremble in the still water under the pines."
    ],
    [
      "North Peak",
      12.6,
      860,
      280,
      "Climb the long switchbacks above the tree line.",
      "Pale rock rises out of the last low clouds."
    ]
  ],
  "movement": {
    "auto": {
      "guide": "expressive",
      "index": "quiet",
      "atlas": "immersive"
    },
    "still": {
      "limit": 0,
      "atmosphere": false,
      "feedback": false,
      "travel": false
    },
    "quiet": {
      "limit": 145,
      "atmosphere": false,
      "feedback": true,
      "travel": false
    },
    "expressive": {
      "limit": 650,
      "atmosphere": true,
      "feedback": true,
      "travel": true
    },
    "immersive": {
      "limit": 950,
      "atmosphere": true,
      "feedback": true,
      "travel": true
    }
  },
  "profiles": [
    {
      "base": 920,
      "elevations": [
        0,
        48,
        81,
        102,
        92,
        130,
        188,
        230,
        218,
        280,
        300,
        338,
        393,
        425,
        458,
        468
      ],
      "places": [
        "Cedar grove",
        "Timberline",
        "Poppy meadow",
        "Alder Pass"
      ]
    },
    {
      "base": 720,
      "elevations": [
        0,
        27,
        33,
        18,
        11,
        26,
        38,
        45,
        29,
        21,
        33,
        14,
        9,
        29,
        42,
        50
      ],
      "places": [
        "West bank",
        "Boat launch",
        "Larch point",
        "Mirror Lake"
      ]
    },
    {
      "base": 1100,
      "elevations": [
        0,
        35,
        123,
        210,
        262,
        243,
        301,
        385,
        464,
        510,
        553,
        635,
        680,
        738,
        780,
        841
      ],
      "places": [
        "Trailhead",
        "Upper basin",
        "Switchbacks",
        "North Peak"
      ]
    }
  ],
  "bindings": {
    "match": {
      "palette": {
        "value": "pine",
        "source": "how-web-studio-improves--fieldwork · 7afd3c3a9f85 · Field guide / palette"
      },
      "font": {
        "value": "book",
        "source": "how-web-studio-improves--fieldwork · 7afd3c3a9f85 · Field guide / font"
      },
      "style": {
        "value": "print",
        "source": "how-web-studio-improves--fieldwork · 7afd3c3a9f85 · Field guide / style"
      },
      "nav": {
        "value": "tabs",
        "source": "how-web-studio-improves--fieldwork · 7afd3c3a9f85 · Field guide / nav"
      },
      "space": {
        "value": "standard",
        "source": "how-web-studio-improves--fieldwork · 7afd3c3a9f85 · Field guide / space"
      },
      "weight": {
        "value": "bold",
        "source": "how-web-studio-improves--fieldwork · 7afd3c3a9f85 · Field guide / weight"
      },
      "scale": {
        "value": "large",
        "source": "how-web-studio-improves--fieldwork · 7afd3c3a9f85 · Field guide / scale"
      }
    },
    "evolve": {
      "weight": {
        "value": "bold",
        "source": "how-web-studio-improves--fieldwork · 7afd3c3a9f85 · Field guide / weight"
      },
      "space": {
        "value": "standard",
        "source": "how-web-studio-improves--fieldwork · 7afd3c3a9f85 · Field guide / space"
      }
    },
    "fresh": {},
    "auto": {
      "font": {
        "value": "book",
        "source": "how-web-studio-improves--fieldwork · 7afd3c3a9f85 · Field guide / font"
      }
    }
  }
};
const initialRequest = {
  "pins": {
    "identity": "evolve",
    "deliveryMedium": "browse",
    "controlSurface": "hybrid",
    "task": "Compare three fictional alpine trails and save one. Make the choices behind each design visible.",
    "investigate": "When does motion improve orientation and when does it interrupt a frequent action?"
  }
};
