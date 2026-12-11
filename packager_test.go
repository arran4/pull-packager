// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager
import("testing";"testing/fstest")
func TestConfig(t *testing.T){
 fsys:=fstest.MapFS{"config.txtar":{Data:[]byte("Description\n-- sources.txt --\narran4/gocdm\n")}}
 files,err:=load(fsys,"config.txtar");if err!=nil||string(files["sources.txt"])!="arran4/gocdm\n"{t.Fatalf("%v %q",err,files)}
}
func TestPaths(t *testing.T){
 for _,p:=range []string{"../README.md","packages/../README.md","packages/.github/a","packages/foo/../../a"}{if permitted("nix",p){t.Fatalf("accepted %s",p)}}
 if !permitted("nix","packages/foo/default.nix"){t.Fatal("rejected valid path")}
}
func TestRender(t *testing.T){
 b,err:=render("{{ .Version }} {{ json .Name }}",TemplateData{Version:"1.2.3",Name:"app"})
 if err!=nil||string(b)!="1.2.3 \"app\""{t.Fatalf("%s %v",b,err)}
}
