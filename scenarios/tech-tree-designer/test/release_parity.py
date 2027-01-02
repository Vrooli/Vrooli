"""Independent parity check. UI is driven through the direct location, HTTP by URL and CLI via its installed command."""
from playwright.sync_api import sync_playwright
import json,subprocess,os,pathlib
from urllib.request import Request,urlopen
from tempfile import TemporaryDirectory
root=pathlib.Path(__file__).resolve().parents[1]
directory=TemporaryDirectory()
t=pathlib.Path(directory.name)
def address(component):
 port=subprocess.check_output(['vrooli','scenario','port','tech-tree-designer',component],text=True)
 return f'http://localhost:{int(port)}/'
def report(d):
 r=json.loads(d.get('replayJson',d.get('replay_json'))); trial=r['runs']['proposed']
 assert d.get('coverage')=='partial' and d.get('outcome')=='blocked'
 assert [q['state'] for q in d['readers']]==['pass','fail']
 assert d['next'].startswith("Update Device Control")
 return dict(receipt_sha256=d.get('receiptSha256',d.get('receipt_sha256')),direct_imports_among_owners=len(r['graph']['directAmongOwners']),
             coverage=d['coverage'],producer=d['producer'],operation=d['operation'],added_response_field=list(trial['reply_changes'])[0],
             producer_alone=d['outcome'],upgrade_first=[q['reader']['owner'] for q in d['readers'] if q['state']=='fail'],
             private_status_impact='unassessed' if any('Private status' in x for x in d['limitations']) else None,
             **{'web-console':{'share_status':trial['web_console_share']['status'],'relays_added_field':'handoff_id' in trial['web_console_share']['relays']},
             'device-control':{'attach_status':trial['device_control_attach']['status'],'error':trial['device_control_attach']['error'],
                               'experimental_attach_status':trial['experimental_device_control_attach']['status'],
                               'share_if_id_forwarded':trial['device_control_attach']['if_relay_copied_all_fields']}})
ui=address('ui')
api=address('api')
with sync_playwright() as p:
 b=p.chromium.launch(executable_path=os.environ.get('CHROME'),args=['--no-sandbox'])
 pg=b.new_page(viewport={'width':1440,'height':940},accept_downloads=True)
 pg.goto(ui+'?world=learning#connect/seat-handoff/agent-manager')
 # An initial inventory read includes the analyzer's 12s fallback plus the
 # repository walk. Allow the UI's 30s read deadline to resolve before clicking.
 test_change=pg.get_by_role('button',name='Test a field change')
 test_change.wait_for(state='visible',timeout=32000)
 test_change.click(timeout=3000)
 pg.get_by_text('Producer alone · blocked').wait_for(timeout=10000)
 with pg.expect_download() as info:pg.get_by_role('button',name='Export assessment').click()
 info.value.save_as(t/'ui-assessment.json')
 b.close()
a=report(json.load(open(t/'ui-assessment.json')))
b=report(json.load(urlopen(Request(api+'vrooli.tech_tree_designer.v1.assessment.AssessmentService/AssessRelease',data=b'{}',headers={'Content-Type':'application/json','Connect-Protocol-Version':'1'}))))
c=report(json.loads(subprocess.check_output(['tech-tree-designer','assess','release','--json'])))
expected=json.loads(subprocess.check_output(['python3','-B',str(root/'test/field/replay.py'),'--expected']))
assert expected==a==b==c,(expected,a,b,c)
print('UI, CLI, API and owner handler receipt agree.',json.dumps(a))
