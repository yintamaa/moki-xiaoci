import assert from "node:assert/strict";
import test from "node:test";
import { noteFilters, noteQuery, noteScopes, projectTags, projectSources } from "../src/packages/memory/catalog.ts";

test("repository choices never resolve connected, stale or unregistered paths as local", () => {
  const node={local:true,online:true,project_access:"ready"};
  const ws={name:"demo",path:"/project",worktree:true};
  const ready={node,ws,pending:false};
  const {tags,repositories}=projectSources([
    ready, {...ready,node:{...node,local:false},ws:{...ws,name:"remote"}},
    {...ready,node:{...node,online:false}}, {...ready,node:{...node,project_access:"pair"}},
    {...ready,pending:true}, {...ready,ws:{...ws,worktree:false}},
    {...ready,ws:{...ws,name:"invalid tag"}}, {...ready,ws:{...ws,path:""}}
  ]);
  assert.deepEqual(tags,["demo","remote"]);
  assert.deepEqual(repositories,[{name:"demo",path:"/project"}]);
});

test("old memory links select the unified view without weakening a pinned item or preferences", () => {
  for (const tab of ["", "active", "library", "__proto__", "unknown"]) {
    assert.equal(noteFilters(new URLSearchParams({tab})).view,"all");
  }
  for (const view of ["pending","archive"]) {
    const filters=noteFilters(new URLSearchParams({tab:view}));
    assert.equal(noteQuery(filters,"word",null,false).toString(),"state="+view+"&q=word");
  }
  const filters={view:"linked",source:"doc",scope:{project:"alpha",topic:"设计"},offset:25};
  const item=noteQuery(filters,"stale","saved",false);
  assert.equal(item.get("item"),"saved");
  assert.equal(item.get("q"),"");
  assert.ok(!item.has("catalog")&&!item.has("source")&&!item.has("offset"));
  const personal=noteQuery(filters,"",null,true);
  assert.equal(personal.get("tab"),"preferences");
  assert.ok(personal.has("interests")&&!personal.has("catalog"));
});

test("an empty project stays scoped when opening knowledge and after removing its final entry", () => {
  const filters=noteFilters(new URLSearchParams({project:"demo"}));
  const params=noteQuery(filters,"",null,false);
  assert.equal(params.get("project"),"demo");
  assert.equal(params.get("project_only"),"1");
  assert.ok(!params.has("topic"));
  const groups=[{project:"demo-2",topic:"指南",count:2},{project:"demo-2",topic:"设计",count:4}];
  const byProject=new Map(noteScopes(groups,filters.scope));
  assert.equal(byProject.get("demo-2").count,6);
  assert.equal(byProject.get("demo").count,0);
  const global=noteQuery({view:"all",scope:{project:"",topic:""}},"",null,false);
  assert.equal(global.get("project_only"),"1");
  assert.equal(global.get("project"),"");
});

test("project labels deduplicate workspace names and avoid invalid tags", () => {
  const tags=projectTags(["notes","sample","notes","调试.一","bad project","#sample","","bad/name","a".repeat(61)]);
  assert.deepEqual(tags.sort(),["notes","sample","调试.一"].sort());
});
