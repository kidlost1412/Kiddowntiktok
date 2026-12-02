package main
import("os";"strings";"testing")
func TestSampleDirectVariants(t *testing.T){
 if os.Getenv("CLIPDESK_DIRECT_QA")!="1"{t.Skip("opt-in live probe")}
 raw,err:=os.ReadFile("qa-links.txt");if err!=nil{t.Fatal(err)}
 links:=strings.Fields(string(raw));client:=transferClient();defer client.CloseIdleConnections()
 for _,i:=range []int{0,3,8}{
  id,link,e:=resolve(t.Context(),links[i]);if e!=nil{t.Fatal(e)}
  data,e:=directMedia(t.Context(),client,link,id)
  t.Logf("%s: %d public variants; %v",id,len(data.Variants),e)
 }
}
