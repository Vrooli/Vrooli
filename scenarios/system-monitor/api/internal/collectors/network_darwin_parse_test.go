package collectors

import "testing"

func TestParseDarwinNetstatInterfacesSkipsAddressRows(t *testing.T) {
	data := `Name       Mtu   Network       Address            Ipkts Ierrs     Ibytes    Opkts Oerrs     Obytes  Coll
lo0        16384 <Link#1>                      86710326     0 190054564762 86710326     0 190054564762     0
lo0        16384 127           127.0.0.1       86710326     - 190054564762 86710326     - 190054564762     -
en0        1500  <Link#4>    f0:18:98:eb:c3:da 80667950     0 68053739021 151090877     0 191115990565     0
en0        1500  192.168.1     192.168.1.176   80667950     - 68053739021 151090877     - 191115990565     -`
	got, err := parseDarwinNetstatInterfaces(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["en0"].bytesRecv != 68053739021 || got["en0"].bytesSent != 191115990565 || got["lo0"].packetsRecv != 86710326 {
		t.Fatalf("parsed counters = %+v", got)
	}
}

func TestParseDarwinNetstatInterfacesRequiresLinkRows(t *testing.T) {
	if _, err := parseDarwinNetstatInterfaces("Name Mtu Network Address\nlo0 16384 127 127.0.0.1 1 0 1 1 0 1 0\n"); err == nil {
		t.Fatal("expected missing link rows to fail")
	}
}

func TestParseDarwinTCPStates(t *testing.T) {
	data := `Active Internet connections (including servers)
Proto Recv-Q Send-Q  Local Address          Foreign Address        (state)          rxbytes      txbytes
tcp4       0      0  192.168.1.175.22       192.168.1.173.60596    ESTABLISHED         8642         4237
tcp4       0      0  127.0.0.1.16914        127.0.0.1.63501        ESTABLISHED         1614        53666
tcp6       0      0  *.*                    *.*                    LISTEN               0            0`
	got, err := parseDarwinTCPStates(data)
	if err != nil {
		t.Fatal(err)
	}
	if got["established"] != 2 || got["listen"] != 1 || got["time_wait"] != 0 || got["total"] != 3 {
		t.Fatalf("states = %+v", got)
	}
}

func TestParseDarwinTCPStatesRejectsHeaderlessOutput(t *testing.T) {
	if _, err := parseDarwinTCPStates("garbage\n"); err == nil {
		t.Fatal("expected headerless netstat output to fail")
	}
}
