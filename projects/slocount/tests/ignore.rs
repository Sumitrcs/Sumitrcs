use slocount::ignore::{Ignore, glob};

#[test]
fn globs() {
    let g = |p: &str, t: &str| glob(p.as_bytes(), t.as_bytes());
    assert!(g("*.rs", "main.rs"));
    assert!(!g("*.rs", "src/main.rs"), "* doesn't cross /");
    assert!(g("src/*.rs", "src/main.rs"));
    assert!(g("**/*.rs", "a/b/c.rs"));
    assert!(g("**/*.rs", "c.rs"), "**/ can match zero directories");
    assert!(g("a/**/b", "a/b"));
    assert!(g("a/**/b", "a/x/y/b"));
    assert!(g("docs/**", "docs/a/b.md"));
    assert!(g("file?.txt", "file1.txt"));
    assert!(!g("file?.txt", "file10.txt"));
    assert!(g("[abc].c", "b.c"));
    assert!(g("[a-c].c", "b.c"));
    assert!(!g("[!a-c].c", "b.c"));
    assert!(g("[!a-c].c", "x.c"));
    assert!(g("[unclosed", "[unclosed"));
    assert!(!g("*.rs", "main.rsx"));
}

#[test]
fn gitignore_rules() {
    let ig = Ignore::parse(
        "",
        "# comment\n\n*.log\nbuild/\n/target\ndocs/*.html\n!keep.log\n\\#notes\n",
    );
    assert_eq!(ig.check("debug.log", false), Some(true));
    assert_eq!(
        ig.check("deep/dir/debug.log", false),
        Some(true),
        "no slash: matches at any depth"
    );
    assert_eq!(
        ig.check("keep.log", false),
        Some(false),
        "negation: the last match wins"
    );
    assert_eq!(ig.check("build", true), Some(true));
    assert_eq!(
        ig.check("build", false),
        None,
        "build/ only matches folders"
    );
    assert_eq!(ig.check("target", true), Some(true));
    assert_eq!(
        ig.check("sub/target", true),
        None,
        "/target is anchored to the root"
    );
    assert_eq!(ig.check("docs/index.html", false), Some(true));
    assert_eq!(ig.check("other/docs/index.html", false), None);
    assert_eq!(ig.check("#notes", false), Some(true));
    assert_eq!(ig.check("main.rs", false), None);
}

#[test]
fn nested_gitignore_is_relative_to_its_folder() {
    let ig = Ignore::parse("web", "/dist\n*.map\n");
    assert_eq!(ig.check("web/dist", true), Some(true));
    assert_eq!(
        ig.check("dist", true),
        None,
        "outside its folder it says nothing"
    );
    assert_eq!(ig.check("web/js/app.js.map", false), Some(true));
    assert_eq!(
        ig.check("website/dist", true),
        None,
        "web is not a prefix of website"
    );
}
