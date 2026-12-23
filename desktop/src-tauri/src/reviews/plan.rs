//! What a review runs: `ws review start` for a pull request's head, with the
//! profiles, model, and permission mode from Settings (ADRs 0032, 0038,
//! 0039).

use super::forge::ForgeKind;
use super::github::PullRequest;
use super::names;
use super::profiles::{self, ProfileChoice};
use super::store::ReviewSettings;
use crate::pty::remote_env;
use crate::runner::{AppError, Runner};
use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct ReviewPlan {
    /// The workspace's `--name`; `ws` picks the same one by default.
    pub name: String,
    pub repo: String,
    pub number: u64,
    /// The pull request's head commit, which `ws` reviews.
    pub head: String,
    /// Empty leaves the choice to `ws` and `config.toml`.
    pub profiles: Vec<ProfileChoice>,
    pub model: String,
    pub permission_mode: String,
    /// The requester's focus, added to the review's prompts.
    #[serde(default)]
    pub focus: String,
    /// The repo's forge, which decides how `ws` finds the pull request.
    #[serde(default)]
    pub forge: ForgeKind,
    /// The environment the review runs on; `None` is this machine.
    #[serde(default)]
    pub environment: Option<String>,
    /// Started with `--isolated`: the pull request's own Claude settings
    /// and hooks aren't loaded (ADR 0098).
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    pub isolated: bool,
    /// The base branch and canonical URL, which an isolated Forgejo review
    /// on this machine is started with.
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub base: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub url: String,
}

impl ReviewPlan {
    /// For a pull request added by URL from a repo that isn't watched.
    pub fn isolate(&mut self, base: &str, url: &str) {
        self.isolated = true;
        self.base = base.to_string();
        self.url = url.to_string();
    }
}

pub fn plan(
    repo_id: &str,
    pr: &PullRequest,
    settings: &ReviewSettings,
    profiles: Vec<ProfileChoice>,
) -> ReviewPlan {
    ReviewPlan {
        name: names::review_name(repo_id, pr.number, &pr.head_ref_oid),
        repo: repo_id.to_string(),
        number: pr.number,
        head: pr.head_ref_oid.clone(),
        profiles,
        model: settings.model.clone(),
        permission_mode: settings.permission_mode.clone(),
        focus: String::new(),
        forge: ForgeKind::Github,
        environment: None,
        isolated: false,
        base: String::new(),
        url: String::new(),
    }
}

/// The plan with Settings' profiles, which needs `ws review profiles` only
/// when the table was changed. A remote plan reads the environment's.
pub async fn build(
    runner: &Runner,
    repo_id: &str,
    pr: &PullRequest,
    settings: &ReviewSettings,
    environment: Option<&str>,
) -> Result<ReviewPlan, AppError> {
    let choices = if settings.profiles.is_empty() {
        Vec::new()
    } else {
        let listed = profiles::list(runner, environment).await?;
        profiles::choices(&listed, &settings.profiles)?
    };
    let mut plan = plan(repo_id, pr, settings, choices);
    plan.environment = remote_env(environment).map(str::to_string);
    Ok(plan)
}

fn non_empty(value: &str) -> Option<&str> {
    Some(value.trim()).filter(|s| !s.is_empty())
}

/// The arguments that name the pull request. GitHub's `ws` reads it by
/// number; Forgejo's is started at its head commit, under the name, or from
/// its URL when isolated and on this machine.
fn target_args(plan: &ReviewPlan, name: &str) -> Result<Vec<String>, AppError> {
    let from_url = plan.isolated && remote_env(plan.environment.as_deref()).is_none();
    Ok(match plan.forge {
        ForgeKind::Github => {
            let mut args = vec!["--pr".to_string(), plan.number.to_string()];
            if name != names::review_name(&plan.repo, plan.number, &plan.head) {
                args.extend(["--name".to_string(), name.to_string()]);
            }
            args.push(plan.repo.clone());
            args
        }
        ForgeKind::Forgejo if from_url => {
            if !plan.url.starts_with("https://") {
                return Err(AppError::new(
                    "usage",
                    "the review needs its pull request's URL",
                ));
            }
            let mut args = vec!["--name".to_string(), name.to_string()];
            if !plan.base.is_empty() {
                args.push(format!("--base={}", plan.base));
            }
            args.push(plan.url.clone());
            args
        }
        ForgeKind::Forgejo => vec![
            "--name".to_string(),
            name.to_string(),
            format!("{}@{}", plan.repo, plan.head),
        ],
    })
}

/// The permission modes a remote review accepts, as `envproto.ReviewPermissionModes`
/// lists them.
const REMOTE_PERMISSION_MODES: [&str; 5] = ["default", "acceptEdits", "plan", "auto", "dontAsk"];

/// The mode to pass. A review reads untrusted pull request content, so a
/// remote one is never started with `bypassPermissions`, and `manual`, an
/// alias of `default`, is sent as `default`.
pub fn permission_mode_for<'a>(
    environment: Option<&str>,
    mode: &'a str,
) -> Result<&'a str, AppError> {
    if remote_env(environment).is_none() {
        return Ok(mode);
    }
    match mode {
        "manual" => Ok("default"),
        "bypassPermissions" => Err(AppError::new(
            "usage",
            "a review on an environment can't run with bypassPermissions: it reads untrusted pull request content",
        )),
        _ if REMOTE_PERMISSION_MODES.contains(&mode) => Ok(mode),
        _ => Err(AppError::new(
            "usage",
            format!("a review on an environment can't run with the permission mode {mode:?}"),
        )),
    }
}

/// `ws review start [--env=E] --json --pr <n> [--name N] <repo> [--profile …]…
/// [--auto …]… -- [--model=M] [--permission-mode=P] [focus]`. Options
/// after `--` carry their value with `=`, since `ws` takes the last
/// argument there for the focus unless it starts with `-`. A Forgejo
/// review is `--name N <repo>@<head>` in place of the `--pr` part.
pub fn start_args(plan: &ReviewPlan) -> Result<Vec<String>, AppError> {
    let name = plan.name.trim();
    if name.is_empty() {
        return Err(AppError::new("usage", "the review needs a workspace name"));
    }
    let mut args: Vec<String> = ["review", "start"].map(str::to_string).to_vec();
    args.extend(crate::commands::env_args(plan.environment.as_deref()));
    args.push("--json".to_string());
    if plan.isolated {
        if plan.permission_mode.trim() == "bypassPermissions" {
            return Err(AppError::new(
                "usage",
                "an isolated review can't run with bypassPermissions: it reads untrusted pull request content",
            ));
        }
        args.push("--isolated".to_string());
    }
    args.extend(target_args(plan, name)?);
    args.extend(plan.profiles.iter().flat_map(ProfileChoice::args));
    let mut after = Vec::new();
    if let Some(model) = non_empty(&plan.model) {
        after.push(format!("--model={model}"));
    }
    if let Some(mode) = non_empty(&plan.permission_mode) {
        let mode = permission_mode_for(plan.environment.as_deref(), mode)?;
        after.push(format!("--permission-mode={mode}"));
    }
    if let Some(focus) = non_empty(&plan.focus) {
        if focus.starts_with('-') {
            return Err(AppError::new(
                "usage",
                "the focus can't start with \"-\": ws review start would take it for an option to claude",
            ));
        }
        after.push(focus.to_string());
    }
    if !after.is_empty() {
        args.push("--".to_string());
        args.extend(after);
    }
    Ok(args)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::reviews::view::tests::{pr, HEAD, REPO};

    fn default_plan() -> ReviewPlan {
        plan(REPO, &pr(42), &ReviewSettings::default(), Vec::new())
    }

    #[test]
    fn plan_names_the_review_after_the_pull_request_and_head() {
        let plan = default_plan();
        assert_eq!(plan.name, "review-buff-bear-42-3f2a9c1");
        assert_eq!((plan.repo.as_str(), plan.number), (REPO, 42));
        assert_eq!(plan.head, HEAD);
    }

    #[test]
    fn default_plan_starts_ws_review_with_the_pull_request_only() {
        assert_eq!(
            start_args(&default_plan()).unwrap(),
            ["review", "start", "--json", "--pr", "42", REPO]
        );
    }

    #[test]
    fn profiles_go_before_the_dash_and_agent_options_after_it() {
        let plan = ReviewPlan {
            profiles: vec![
                ProfileChoice {
                    name: "security".to_string(),
                    model: "opus".to_string(),
                    auto: false,
                },
                ProfileChoice {
                    name: "go".to_string(),
                    model: String::new(),
                    auto: true,
                },
            ],
            model: "sonnet".to_string(),
            permission_mode: "plan".to_string(),
            focus: "  Look hard at the SQL.  ".to_string(),
            ..default_plan()
        };
        assert_eq!(
            start_args(&plan).unwrap(),
            [
                "review",
                "start",
                "--json",
                "--pr",
                "42",
                REPO,
                "--profile",
                "security:opus",
                "--auto",
                "go",
                "--",
                "--model=sonnet",
                "--permission-mode=plan",
                "Look hard at the SQL."
            ]
        );
    }

    #[test]
    fn model_without_focus_keeps_its_value_attached() {
        let plan = ReviewPlan {
            model: "opus".to_string(),
            ..default_plan()
        };
        let args = start_args(&plan).unwrap();
        assert_eq!(args[args.len() - 2..], ["--", "--model=opus"]);
    }

    #[test]
    fn edited_name_is_passed() {
        let plan = ReviewPlan {
            name: "careful-look".to_string(),
            ..default_plan()
        };
        let args = start_args(&plan).unwrap();
        assert_eq!(args[5..8], ["--name", "careful-look", REPO]);
    }

    #[test]
    fn focus_starting_with_a_dash_is_refused() {
        let plan = ReviewPlan {
            focus: "- the SQL".to_string(),
            ..default_plan()
        };
        assert_eq!(start_args(&plan).unwrap_err().code, "usage");
    }

    #[test]
    fn empty_name_is_refused() {
        let plan = ReviewPlan {
            name: " ".to_string(),
            ..default_plan()
        };
        assert_eq!(start_args(&plan).unwrap_err().code, "usage");
    }

    fn remote_plan() -> ReviewPlan {
        ReviewPlan {
            environment: Some("linux-server".to_string()),
            ..default_plan()
        }
    }

    #[test]
    fn remote_start_args_put_env_after_start() {
        assert_eq!(
            start_args(&remote_plan()).unwrap(),
            [
                "review",
                "start",
                "--env=linux-server",
                "--json",
                "--pr",
                "42",
                REPO
            ]
        );
        let local = ReviewPlan {
            environment: Some("local".to_string()),
            ..default_plan()
        };
        assert_eq!(
            start_args(&local).unwrap(),
            start_args(&default_plan()).unwrap()
        );
    }

    #[test]
    fn remote_start_args_drop_other_claude_flags() {
        let plan = ReviewPlan {
            model: "sonnet".to_string(),
            permission_mode: "plan".to_string(),
            focus: "the SQL".to_string(),
            ..remote_plan()
        };
        let args = start_args(&plan).unwrap();
        let dash = args.iter().position(|a| a == "--").unwrap();
        assert_eq!(
            args[dash + 1..],
            ["--model=sonnet", "--permission-mode=plan", "the SQL"]
        );
        assert_eq!(args.iter().filter(|a| a.starts_with("--env")).count(), 1);
    }

    #[test]
    fn remote_start_args_refuse_bypass_permissions() {
        let plan = ReviewPlan {
            permission_mode: "bypassPermissions".to_string(),
            ..remote_plan()
        };
        assert_eq!(start_args(&plan).unwrap_err().code, "usage");
    }

    #[test]
    fn remote_start_args_refuse_unlisted_mode() {
        let plan = ReviewPlan {
            permission_mode: "yolo".to_string(),
            ..remote_plan()
        };
        assert_eq!(start_args(&plan).unwrap_err().code, "usage");
    }

    #[test]
    fn remote_start_args_map_manual_to_default() {
        let plan = ReviewPlan {
            permission_mode: "manual".to_string(),
            ..remote_plan()
        };
        let args = start_args(&plan).unwrap();
        assert_eq!(args[args.len() - 2..], ["--", "--permission-mode=default"]);
    }

    #[test]
    fn local_start_args_keep_bypass_permissions_and_manual() {
        for mode in ["bypassPermissions", "manual"] {
            let plan = ReviewPlan {
                permission_mode: mode.to_string(),
                ..default_plan()
            };
            let args = start_args(&plan).unwrap();
            assert_eq!(args[args.len() - 1], format!("--permission-mode={mode}"));
            let named_local = ReviewPlan {
                environment: Some("local".to_string()),
                ..plan
            };
            assert_eq!(start_args(&named_local).unwrap(), args);
        }
    }

    #[test]
    fn plan_json_without_environment_is_local() {
        let mut json = serde_json::to_value(default_plan()).unwrap();
        json.as_object_mut().unwrap().remove("environment");
        let plan: ReviewPlan = serde_json::from_value(json).unwrap();
        assert_eq!(plan.environment, None);
    }

    #[test]
    fn plan_defaults_to_github() {
        assert_eq!(default_plan().forge, ForgeKind::Github);
    }

    #[test]
    fn plan_json_without_forge_is_github() {
        let mut json = serde_json::to_value(default_plan()).unwrap();
        json.as_object_mut().unwrap().remove("forge");
        let plan: ReviewPlan = serde_json::from_value(json).unwrap();
        assert_eq!(plan.forge, ForgeKind::Github);
    }

    #[test]
    fn forgejo_plan_starts_at_head_commit_with_name() {
        let plan = ReviewPlan {
            repo: "git.example.com/team/svc".to_string(),
            name: "review-svc-15262-8db6637".to_string(),
            number: 15262,
            head: "8db6637666e157ddd3af5d5033ac7edc347f2c10".to_string(),
            profiles: vec![ProfileChoice {
                name: "go".to_string(),
                model: String::new(),
                auto: false,
            }],
            model: "sonnet".to_string(),
            forge: ForgeKind::Forgejo,
            ..default_plan()
        };
        assert_eq!(
            start_args(&plan).unwrap(),
            [
                "review",
                "start",
                "--json",
                "--name",
                "review-svc-15262-8db6637",
                "git.example.com/team/svc@8db6637666e157ddd3af5d5033ac7edc347f2c10",
                "--profile",
                "go",
                "--",
                "--model=sonnet"
            ]
        );
    }

    #[test]
    fn forgejo_empty_name_is_refused() {
        let plan = ReviewPlan {
            name: String::new(),
            forge: ForgeKind::Forgejo,
            ..default_plan()
        };
        assert_eq!(start_args(&plan).unwrap_err().code, "usage");
    }

    #[test]
    fn github_start_args_are_unchanged() {
        let plan = ReviewPlan {
            name: "careful-look".to_string(),
            ..default_plan()
        };
        assert_eq!(
            start_args(&plan).unwrap(),
            [
                "review",
                "start",
                "--json",
                "--pr",
                "42",
                "--name",
                "careful-look",
                REPO
            ]
        );
    }

    const URL: &str = "https://git.example.com/team/svc/pulls/7";

    fn isolated(forge: ForgeKind, environment: Option<&str>) -> ReviewPlan {
        let mut plan = ReviewPlan {
            name: "n".to_string(),
            repo: "git.example.com/team/svc".to_string(),
            number: 7,
            head: HEAD.to_string(),
            forge,
            environment: environment.map(str::to_string),
            ..default_plan()
        };
        plan.isolate("release/1", URL);
        plan
    }

    #[test]
    fn isolated_github_keeps_the_number_form() {
        let args = start_args(&isolated(ForgeKind::Github, None)).unwrap();
        assert_eq!(
            args,
            [
                "review",
                "start",
                "--json",
                "--isolated",
                "--pr",
                "7",
                "--name",
                "n",
                "git.example.com/team/svc"
            ]
        );
    }

    #[test]
    fn isolated_forgejo_on_this_machine_starts_from_the_url() {
        for environment in [None, Some("local")] {
            let args = start_args(&isolated(ForgeKind::Forgejo, environment)).unwrap();
            assert_eq!(
                args,
                [
                    "review",
                    "start",
                    "--json",
                    "--isolated",
                    "--name",
                    "n",
                    "--base=release/1",
                    URL
                ]
            );
        }
    }

    #[test]
    fn isolated_forgejo_on_an_environment_starts_at_the_head() {
        let args = start_args(&isolated(ForgeKind::Forgejo, Some("linux-server"))).unwrap();
        assert_eq!(
            args,
            [
                "review",
                "start",
                "--env=linux-server",
                "--json",
                "--isolated",
                "--name",
                "n",
                &format!("git.example.com/team/svc@{HEAD}")
            ]
        );
    }

    #[test]
    fn isolated_forgejo_without_a_url_is_refused() {
        let plan = ReviewPlan {
            url: "--model=x".to_string(),
            ..isolated(ForgeKind::Forgejo, None)
        };
        assert_eq!(start_args(&plan).unwrap_err().code, "usage");
    }

    #[test]
    fn isolated_reviews_never_bypass_permissions() {
        for environment in [None, Some("linux-server")] {
            let plan = ReviewPlan {
                permission_mode: " bypassPermissions ".to_string(),
                ..isolated(ForgeKind::Github, environment)
            };
            assert_eq!(start_args(&plan).unwrap_err().code, "usage");
        }
    }

    #[test]
    fn a_plan_that_isnt_isolated_serializes_as_before() {
        let json = serde_json::to_value(default_plan()).unwrap();
        for key in ["isolated", "base", "url"] {
            assert!(json.get(key).is_none(), "{key}");
        }
        let plan: ReviewPlan = serde_json::from_value(json).unwrap();
        assert!(!plan.isolated);
    }
}
