// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
 "bytes"
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "fmt"
 "io"
 "io/fs"
 "net/url"
 "os"
 "os/exec"
 "path"
 "regexp"
 "sort"
 "strings"
 "text/template"

 "golang.org/x/tools/txtar"
)

//go:generate go run github.com/arran4/go-subcommand/cmd/gosubc@v0.0.36 generate --emit-go-generate=false

const indexName = "pull-packager.json"
var repoPattern = regexp.MustCompile("^[-A-Za-z0-9_.]+/[-A-Za-z0-9_.]+$")
var namePattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_.+-]*$")

type Asset struct {
 Name string `json:"name"`
 URL string `json:"url"`
 SHA256 string `json:"sha256"`
}
type ReleaseInfo struct {
 Tag string `json:"tagName"`
 Draft bool `json:"isDraft"`
 Prerelease bool `json:"isPrerelease"`
 Assets []Asset `json:"assets"`
}
type Config struct {
 Name string `json:"name"`
 Description string `json:"description"`
 Homepage string `json:"homepage"`
 License string `json:"license"`
 Targets map[string]Target `json:"targets"`
}
type Target struct {
 ID string `json:"id"`
 Asset string `json:"asset"`
 Type string `json:"type"`
 Category string `json:"category"`
 Filename string `json:"filename"`
}
type TemplateData struct {
 Name, Description, Homepage, License, Repository, Tag, Version string
 Target Target
 Assets []Asset
 Asset Asset
}
type File struct {
 Target string `json:"target"`
 Asset string `json:"asset"`
 Path string `json:"path"`
 SHA256 string `json:"sha256"`
}
type Index struct {
 Version int `json:"version"`
 Repository string `json:"repository"`
 Tag string `json:"tag"`
 Files []File `json:"files"`
}

func gh(ctx context.Context, out io.Writer, args ...string) error {
 cmd := exec.CommandContext(ctx, "gh", args...)
 cmd.Stdout, cmd.Stderr = out, os.Stderr
 return cmd.Run()
}
func readRelease(ctx context.Context, repo, tag string) (ReleaseInfo,error) {
 var out bytes.Buffer
 var rel ReleaseInfo
 if !repoPattern.MatchString(repo) { return rel, fmt.Errorf("invalid repository %q",repo) }
 args := []string{"release","view","--repo",repo,"--json","tagName,isDraft,isPrerelease,assets"}
 if tag!="" { args=append(args,"--",tag) }
 if err:=gh(ctx,&out,args...); err!=nil {return rel,err}
 err:=json.Unmarshal(out.Bytes(),&rel)
 for i:=range rel.Assets {
  rel.Assets[i].URL="https://github.com/"+repo+"/releases/download/"+url.PathEscape(rel.Tag)+"/"+url.PathEscape(rel.Assets[i].Name)
 }
 return rel,err
}
func download(ctx context.Context, repo,tag,name string, out io.Writer) error {
 if !namePattern.MatchString(name) {return fmt.Errorf("invalid asset name %q",name)}
 return gh(ctx,out,"release","download","--repo",repo,"--pattern",name,"--output","-","--",tag)
}
func digest(b []byte) string { h:=sha256.Sum256(b);return hex.EncodeToString(h[:]) }
func load(fsys fs.FS, filename string) (map[string][]byte,error) {
 raw,err:=fs.ReadFile(fsys,filename);if err!=nil{return nil,err}
 files:=map[string][]byte{}
 for _,f:=range txtar.Parse(raw).Files {
  if !fs.ValidPath(f.Name) || f.Name=="." || strings.Contains(f.Name,"\\") {return nil,fmt.Errorf("invalid archive path %q",f.Name)}
  if _,ok:=files[f.Name];ok{return nil,fmt.Errorf("duplicate %s",f.Name)}
  files[f.Name]=f.Data
 }
 return files,nil
}

func destination(target,id,version,filename string)(string,error){
 if !namePattern.MatchString(id)||!namePattern.MatchString(version)||!namePattern.MatchString(filename){return "",fmt.Errorf("invalid package identity or filename")}
 switch target{
 case "homebrew":return path.Join("Formula",filename),nil
 case "cask":return path.Join("Casks",filename),nil
 case "scoop":return path.Join("bucket",filename),nil
 case "winget":
  parts:=strings.Split(id,".");if len(parts)<2{return "",fmt.Errorf("WinGet ID requires publisher and package")}
  for _,p:=range parts{if !namePattern.MatchString(p){return "",fmt.Errorf("invalid WinGet ID")}}
  return path.Join("manifests",strings.ToLower(id[:1]),strings.Join(parts,"/"),version,filename),nil
 case "arch","nix","chocolatey":return path.Join("packages",id,filename),nil
 case "flatpak":return path.Join("bundles",id,filename),nil
 default:return "",fmt.Errorf("unsupported target %q",target)
 }
}

// inferAsset only accepts an unambiguous platform-specific match. Explicit selection wins.
func inferAsset(assets []Asset, target string)(string,error){
 var found []string
 for _,a:=range assets{
  n:=strings.ToLower(a.Name)
  if a.Name==indexName {continue}
  archive:=strings.HasSuffix(n,".zip")||strings.HasSuffix(n,".tar.gz")||strings.HasSuffix(n,".tgz")||strings.HasSuffix(n,".tar.xz")
  linux:=strings.Contains(n,"linux")
  mac:=strings.Contains(n,"darwin")||strings.Contains(n,"macos")||strings.Contains(n,"osx")
  windows:=strings.Contains(n,"windows")||strings.Contains(n,"win64")||strings.Contains(n,"win32")
  match:=false
  switch target{
  case "flatpak":match=strings.HasSuffix(n,".flatpak")
  case "homebrew":match=mac&&archive
  case "cask":match=mac&&(strings.HasSuffix(n,".dmg")||archive)
  case "scoop":match=windows&&(archive||strings.HasSuffix(n,".exe"))
  case "winget":match=windows&&strings.HasSuffix(n,".exe")
  case "arch","nix":match=linux&&archive
  }
  if match{found=append(found,a.Name)}
 }
 if len(found)!=1{return "",fmt.Errorf("%s: expected one matching release asset; found %v; set asset explicitly",target,found)}
 return found[0],nil
}

func chooseAsset(assets []Asset, name string)(Asset,error){
 var found []Asset
 for _,a:=range assets{if a.Name==name{found=append(found,a)}}
 if len(found)!=1{return Asset{},fmt.Errorf("expected exactly one asset named %q",name)}
 return found[0],nil
}
func rubyClass(name string)string{
 var result strings.Builder
 for _,part:=range strings.FieldsFunc(name,func(r rune)bool{return r=='-'||r=='_'||r=='.'||r=='+'}){
  if part!=""{result.WriteString(strings.ToUpper(part[:1])+part[1:])}
 }
 return result.String()
}
func render(text string,d TemplateData)([]byte,error){
 t,err:=template.New("package").Option("missingkey=error").Funcs(template.FuncMap{"rubyClass":rubyClass,"json":func(v any)(string,error){b,e:=json.Marshal(v);return string(b),e},"asset":func(name string)(Asset,error){return chooseAsset(d.Assets,name)}}).Parse(text)
 if err!=nil{return nil,err}
 var b bytes.Buffer
 err=t.Execute(&b,d);return b.Bytes(),err
}
func writeOutput(root *os.Root,p string,b []byte)error{
 if !fs.ValidPath(p)||p=="."||strings.Contains(p,"\\"){return fmt.Errorf("unsafe output path %q",p)}
 if err:=root.MkdirAll(path.Dir(p),0755);err!=nil{return err}
 return root.WriteFile(p,b,0644)
}
func openOutput(output string)(*os.Root,error){
 if err:=os.Mkdir(output,0755);err!=nil{return nil,fmt.Errorf("output must be a new directory: %w",err)}
 return os.OpenRoot(output)
}

// Release is a subcommand `pull-packager release` -- Render and upload package definitions to an existing release.
// Flags:
//   config: --config (default: ".pull-packaging.txtar")
//   tag: --tag
//   output: --output (default: "candidate")
//   upload: --upload
func Release(config,tag,output string,upload bool)error{
 return release(context.Background(),os.DirFS("."),os.Getenv("GITHUB_REPOSITORY"),config,tag,output,upload)
}
func release(ctx context.Context, fsys fs.FS,repo,config,tag,output string,upload bool)error{
 files,err:=load(fsys,config);if err!=nil{return err}
 var c Config
 if err=json.Unmarshal(files["config.json"],&c);err!=nil{return err}
 if c.Name==""{c.Name=path.Base(repo)}
 if c.Homepage==""{c.Homepage="https://github.com/"+repo}
 if !namePattern.MatchString(c.Name){return fmt.Errorf("invalid application name")}
 if c.Description==""{c.Description=c.Name}
 if tag==""{tag=os.Getenv("GITHUB_REF_NAME")}
 if tag==""{return fmt.Errorf("release tag required")}
 rel,err:=readRelease(ctx,repo,tag);if err!=nil{return err}
 if upload&&!rel.Draft{return fmt.Errorf("initial uploader requires a draft release; publish after uploading")}
 for _,a:=range rel.Assets{if a.Name==indexName{return fmt.Errorf("release already has a completed package index")}}
 root,err:=openOutput(output);if err!=nil{return err};defer root.Close()
 index:=Index{Version:1,Repository:repo,Tag:rel.Tag}
 keys:=make([]string,0,len(c.Targets));for k:=range c.Targets{keys=append(keys,k)};sort.Strings(keys)
 if len(keys)==0{return fmt.Errorf("no targets configured")}
 used:=map[string]bool{}
 hashes:=map[string]string{}
 for _,target:=range keys{
  cfg:=c.Targets[target];if cfg.ID==""{cfg.ID=c.Name}
  if cfg.Asset==""{
   cfg.Asset,err=inferAsset(rel.Assets,target);if err!=nil{return err}
  }
  selected,err:=chooseAsset(rel.Assets,cfg.Asset);if err!=nil{return err}
  if hashes[selected.Name]==""{
   h:=sha256.New();if err=download(ctx,repo,rel.Tag,selected.Name,h);err!=nil{return err}
   hashes[selected.Name]=hex.EncodeToString(h.Sum(nil))
  }
  selected.SHA256=hashes[selected.Name]
  if target=="flatpak"{
   if !strings.HasSuffix(selected.Name,".flatpak"){return fmt.Errorf("flatpak needs an existing .flatpak bundle")}
   dest,err:=destination(target,cfg.ID,strings.TrimPrefix(rel.Tag,"v"),selected.Name);if err!=nil{return err}
   index.Files=append(index.Files,File{target,selected.Name,dest,selected.SHA256});continue
  }
  d:=TemplateData{c.Name,c.Description,c.Homepage,c.License,repo,rel.Tag,strings.TrimPrefix(rel.Tag,"v"),cfg,rel.Assets,selected}
  // Only the selected artifact is hashed. The asset helper exposes the inventory.
  for i:=range d.Assets{d.Assets[i].SHA256=hashes[d.Assets[i].Name]}
  recipe,ok:=recipes[target];if !ok{return fmt.Errorf("no starter recipe for %s",target)}
  body:=recipe.Body
  if b,ok:=files[target+".tmpl"];ok{body=string(b)}
  filename:=strings.ReplaceAll(recipe.Filename,"NAME",cfg.ID)
  if cfg.Filename!=""{filename=cfg.Filename}
  dest,err:=destination(target,cfg.ID,d.Version,filename);if err!=nil{return err}
  b,err:=render(body,d);if err!=nil{return fmt.Errorf("%s: %w",target,err)}
  assetName:=strings.ReplaceAll(recipe.Asset,"NAME",cfg.ID)
  if used[assetName]{return fmt.Errorf("duplicate output asset %s",assetName)};used[assetName]=true
  for _,a:=range rel.Assets{if a.Name==assetName{return fmt.Errorf("release asset already exists: %s",assetName)}}
  if err=writeOutput(root,assetName,b);err!=nil{return err}
  index.Files=append(index.Files,File{target,assetName,dest,digest(b)})
 }
 b,err:=json.MarshalIndent(index,"","  ");if err!=nil{return err}
 if err=writeOutput(root,indexName,append(b,'\n'));err!=nil{return err}
 if !upload{return nil}
 for _,f:=range index.Files{if f.Target=="flatpak"{continue};if err=gh(ctx,os.Stdout,"release","upload",rel.Tag,path.Join(output,f.Asset),"--repo",repo);err!=nil{return err}}
 return gh(ctx,os.Stdout,"release","upload",rel.Tag,path.Join(output,indexName),"--repo",repo)
}

func permitted(target,p string)bool{
 prefixes:=map[string]string{"homebrew":"Formula/","cask":"Casks/","scoop":"bucket/","winget":"manifests/","arch":"packages/","nix":"packages/","chocolatey":"packages/","flatpak":"bundles/"}
 prefix:=prefixes[target]
 return prefix!=""&&strings.HasPrefix(p,prefix)&&fs.ValidPath(p)&&!strings.Contains(p,"\\")&&!strings.Contains(p,"/.")
}

// Pull is a subcommand `pull-packager pull` -- Stage package files from trusted repositories.
// Flags:
//   config: --config (default: ".pull-packaging.txtar")
//   target: --target (required)
//   output: --output (default: "candidate")
func Pull(config,target,output string)error{
 return pull(context.Background(),os.DirFS("."),config,target,output)
}
func pull(ctx context.Context,fsys fs.FS,config,target,output string)error{
 files,err:=load(fsys,config);if err!=nil{return err}
 sources,ok:=files["sources.txt"];if !ok{return fmt.Errorf("sources.txt missing")}
 root,err:=openOutput(output);if err!=nil{return err};defer root.Close()
 seen:=map[string]string{}
 for _,line:=range strings.Split(string(sources),"\n"){
  repo:=strings.TrimSpace(line);if repo==""||strings.HasPrefix(repo,"#"){continue}
  rel,err:=readRelease(ctx,repo,"");if err!=nil{return err}
  if rel.Draft||rel.Prerelease{continue}
  if _,err=chooseAsset(rel.Assets,indexName);err!=nil{continue}
  var buf bytes.Buffer
  if err=download(ctx,repo,rel.Tag,indexName,&buf);err!=nil{return err}
  if buf.Len()>1024*1024{return fmt.Errorf("package index exceeds 1 MiB")}
  var idx Index
  if err=json.Unmarshal(buf.Bytes(),&idx);err!=nil{return err}
  if idx.Version!=1||idx.Repository!=repo||idx.Tag!=rel.Tag{return fmt.Errorf("index identity mismatch")}
  for _,f:=range idx.Files{
   if f.Target!=target&&!(target=="homebrew"&&f.Target=="cask"){continue}
   if !permitted(f.Target,f.Path){return fmt.Errorf("invalid destination %s",f.Path)}
   if old,ok:=seen[f.Path];ok{return fmt.Errorf("collision %s: %s and %s",f.Path,old,repo)};seen[f.Path]=repo
   if _,err=chooseAsset(rel.Assets,f.Asset);err!=nil{return err}
   h:=sha256.New()
   if err=root.MkdirAll(path.Dir(f.Path),0755);err!=nil{return err}
   out,err:=root.OpenFile(f.Path,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0644);if err!=nil{return err}
   err=download(ctx,repo,rel.Tag,f.Asset,io.MultiWriter(out,h));closeErr:=out.Close()
   if err!=nil{return err};if closeErr!=nil{return closeErr}
   if hex.EncodeToString(h.Sum(nil))!=f.SHA256{return fmt.Errorf("checksum mismatch: %s",f.Asset)}
  }
 }
 return nil
}
