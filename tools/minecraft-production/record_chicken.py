#!/usr/bin/env python3
"""Record the chicken automaton in a dedicated Pumpkin world and Xvfb display."""

import argparse
import json
import os
import re
import signal
import subprocess
import time
from pathlib import Path

from chicken_ca import steps
from disk_job import disk_job


def record(root, run, binary, port):
    run.mkdir()
    world = run / "server"
    world.mkdir()
    (world/'pumpkin.toml').write_text(f'''
    seed = "20261127"
    default_gamemode = "Spectator"
    [networking.java]
    address = "127.0.0.1:{port}"
    encryption = false
    online_mode = false
    view_distance = 4
    simulation_distance = 4
    [networking.bedrock]
    enabled = false
    [networking.management]
    enabled = false
    [telemetry]
    enabled = false
    [update_checker]
    enabled = false
    ''')
    game = run / "client"
    game.mkdir()
    (game / "options.txt").write_text('overrideWidth:640\noverrideHeight:960\nfullscreen:false\nenableVsync:false\nrenderDistance:4\nsimulationDistance:4\nmaxFps:30\ncloudStatus:off\n')
    def wait_for(log, pattern, proc, limit=60):
        for _ in range(limit*5):
            lines=log.read_text(errors='replace')
            if re.search(pattern,lines):
                return
            if proc.poll() is not None:
                raise RuntimeError(f'{log.name} exited {proc.returncode}: {lines[-4000:]}')
            time.sleep(.2)
        raise RuntimeError(f'{pattern} timed out in {log}: {lines[-4000:]}')

    procs=[]
    def spawn(args, name, **kwargs):
        log=run/(name+'.log')
        with log.open('w') as f:
            p=subprocess.Popen(args,stdout=f,stderr=subprocess.STDOUT,**kwargs)
        procs.append(p)
        return p,log

    try:
        display=run/'display'
        with display.open('w') as f:
            x,xlog=spawn(['Xvfb','-displayfd',str(f.fileno()),'-screen','0','640x960x24','-nolisten','tcp','-noreset'],'xvfb',pass_fds=(f.fileno(),))
        wait_for(display,r'\d+',x,10)
        env={**os.environ,'DISPLAY':':'+display.read_text().strip(),'SDL_VIDEODRIVER':'x11','LIBGL_ALWAYS_SOFTWARE':'1'}
        server,slog=spawn([str(binary)],'pumpkin',cwd=world,stdin=subprocess.PIPE,text=True)
        wait_for(slog,'Server is now running',server,15)
        java,jlog=spawn([str(root/'jre/bin/java'),'-Xmx2G','-XX:ActiveProcessorCount=6','--enable-native-access=ALL-UNNAMED','--add-exports','java.base/jdk.internal.misc=ALL-UNNAMED',
            '-Dorg.lwjgl.system.SharedLibraryExtractPath='+str(game / "natives"),
            '-cp',(root/'classpath').read_text(),'net.minecraft.client.main.Main','--username','ProductionCam',
            '--version','26.3','--gameDir',str(game),'--assetsDir',str(root/'assets'),'--assetIndex','34','--uuid','a823a5d93b724bb18834cca113ec318a','--accessToken','0',
            '--width','640','--height','960','--quickPlayMultiplayer',f"127.0.0.1:{port}"],'client',cwd=game,env=env)
        wait_for(slog,r'ProductionCam.*joined|joined.*ProductionCam|logged in',server,80)
        time.sleep(4)
        def cmds(*commands):
            server.stdin.write('\n'.join(commands)+'\n')
            server.stdin.flush()
        actor = '@e[type=minecraft:chicken,tag=ca_actor,limit=1]'
        def point(x,z):
            return 4*x + .5, 4*z + .5
        def command(line, expected):
            with slog.open() as log:
                log.seek(0,2)
                cmds(line)
                deadline=time.monotonic()+5
                while time.monotonic()<deadline:
                    answer=log.readline()
                    if expected in answer:
                        return
                    if 'Test failed' in answer or 'not loaded' in answer or 'Wrong teleport id' in answer:
                        raise RuntimeError(f'{line}: {answer.strip()}')
                    if not answer:
                        time.sleep(.015)
            raise RuntimeError(f'No confirmation for {line}')
        command('tp ProductionCam 1.0 145 1.0 180 90', 'Teleported')
        time.sleep(2)
        command('time set day','1000 tick')
        command('weather clear','weather to clear')
        command('fill -38 119 -38 38 119 38 minecraft:grass_block','filled')
        command('fill -18 120 -10 10 120 14 minecraft:gray_concrete','filled')
        for z in range(-2,4):
            for x in range(-4,3):
                bx,bz=4*x,4*z
                command(f'fill {bx-1} 120 {bz-1} {bx+1} 120 {bz+1} minecraft:white_concrete','filled')
        for tree_x, tree_z in ((-4, 17), (4, 19)):
            command(f'fill {tree_x} 120 {tree_z} {tree_x} 125 {tree_z} minecraft:oak_log', 'filled')
            command(f'fill {tree_x-2} 124 {tree_z-2} {tree_x+2} 126 {tree_z+2} minecraft:oak_leaves', 'filled')
            command(f'fill {tree_x-1} 127 {tree_z-1} {tree_x+1} 127 {tree_z+1} minecraft:oak_leaves', 'filled')
        cmds(f'kill {actor}')
        command('summon minecraft:chicken 0.5 121 0.5 {NoAI:1b,Invulnerable:1b,Tags:["ca_actor"]}', 'Summoned')
        command(f'execute if entity {actor}','Test passed')
        command(f'tp {actor} 0.5 121 0.5 0 0','Teleported')
        command('tp ProductionCam 0.5 121.6 -2.4 0 28', 'Teleported')
        time.sleep(.9)
        subprocess.run(['xdotool','key','F1'],env=env,check=True)
        time.sleep(.5)
        recorder,rlog=spawn(['ffmpeg','-y','-hide_banner','-loglevel','warning','-f','x11grab','-draw_mouse','0','-framerate','30','-video_size','640x960','-i',env['DISPLAY'],'-c:v','libx264','-threads','4','-preset','veryfast','-crf','17','-pix_fmt','yuv420p',str(run/'gameplay.mp4')],'capture',env=env)
        t0=time.monotonic()
        events=[]
        time.sleep(2.7)
        command('tp ProductionCam 2.5 127.5 -9.5 0 32', 'Teleported')
        time.sleep(.35)
        for i,((x,z),was_dark,yaw,(nx,nz)) in enumerate(steps(24),1):
            bx,bz=4*x,4*z
            px,pz=point(x,z)
            qx,qz=point(nx,nz)
            before,after=('black_concrete','white_concrete') if was_dark else ('white_concrete','black_concrete')
            command(f'execute if block {bx} 120 {bz} minecraft:{before}','Test passed')
            command(f'tp {actor} {px} 121 {pz} {yaw} 0','Teleported')
            turn=time.monotonic()-t0
            time.sleep(.45 if i<=5 else .18)
            command(f'execute at {actor} run setblock ~ ~-1 ~ minecraft:{after}','Changed the block')
            command(f'fill {bx-1} 120 {bz-1} {bx+1} 120 {bz+1} minecraft:{after}','filled')
            command(f'execute if block {bx} 120 {bz} minecraft:{after}','Test passed')
            flip=time.monotonic()-t0
            time.sleep(.65 if i<=5 else .22)
            for j in range(1,5):
                fx=px+(qx-px)*j/4
                fz=pz+(qz-pz)*j/4
                command(f'tp {actor} {fx} 121 {fz} {yaw} 0','Teleported')
                time.sleep(.09 if i<=5 else .045)
            events.append(dict(step=i,cell=[x,z],was_dark=was_dark,turn=turn,flip=flip,step_done=time.monotonic()-t0))
            time.sleep(.35 if i<=5 else .15)
            if i == 5:
                command('tp ProductionCam -3.0 163 1.0 180 90','Teleported')
                time.sleep(.5)
        time.sleep(1)
        command('tp ProductionCam -7.5 122.4 12.4 180 32', 'Teleported')
        time.sleep(3)
        recorder.send_signal(signal.SIGINT)
        recorder.wait(timeout=12)
        if not (run/'gameplay.mp4').stat().st_size > 10000:
            raise RuntimeError('No usable capture')
        (run/'events.json').write_text(json.dumps(events,indent=2)+'\n')
        print('Captured',run/'gameplay.mp4')
    finally:
        if "server" in locals() and server.poll() is None:
            try:
                server.stdin.write("stop\n")
                server.stdin.flush()
                server.wait(timeout=10)
            except (BrokenPipeError, subprocess.TimeoutExpired):
                pass
        for p in reversed(procs):
            if p.poll() is None:
                p.terminate()
                try: p.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    p.kill()
                    p.wait()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--client", type=Path, required=True,
                        help="Staged Java 26.3 client with classpath, JRE, and assets")
    parser.add_argument("--pumpkin", type=Path,
                        help="Verified Pumpkin executable (defaults to the managed binary)")
    parser.add_argument("--take", type=Path, required=True,
                        help="New output directory for the world, logs, video, and cues")
    parser.add_argument("--port", type=int, default=25576)
    args = parser.parse_args()
    if not 1024 <= args.port <= 65535:
        parser.error("--port must be between 1024 and 65535")
    binary = args.pumpkin
    if binary is None:
        resolved = subprocess.check_output(["resource-pumpkin", "capture-executable"], text=True)
        binary = Path(resolved.strip())
    take = args.take.resolve()
    with disk_job(take, "world-and-recording", 1024**3):
        record(args.client.resolve(strict=True), take,
               binary.resolve(strict=True), args.port)


if __name__ == "__main__":
    main()
