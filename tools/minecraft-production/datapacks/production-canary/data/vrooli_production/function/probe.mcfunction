summon minecraft:chicken 0.5 121 0.5 {NoAI:1b,Tags:["vrooli_production_probe"]}
execute if entity @e[type=minecraft:chicken,tag=vrooli_production_probe,limit=1]
kill @e[type=minecraft:chicken,tag=vrooli_production_probe,limit=1]
