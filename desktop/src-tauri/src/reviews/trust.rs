//! Whether an agent on a pull request may load the repo's own Claude
//! settings and hooks (ADR 0098). Every launcher of one asks here: review
//! start, the fix agent and Ask.

use super::plan::ReviewPlan;
use super::store::ReviewsState;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Trust {
    Trusted,
    Untrusted,
}

impl Trust {
    /// Watching a repo is how a person says they trust it, so one that is
    /// missing from the watch list is untrusted.
    pub fn of(saved: &ReviewsState, repo: &str) -> Self {
        if saved.watch(repo).watch {
            Self::Trusted
        } else {
            Self::Untrusted
        }
    }
}

/// An untrusted repo's review is isolated, with the base branch and URL of
/// the pull request added by URL. Whatever the plan had for these is
/// replaced.
pub fn isolate(saved: &ReviewsState, plan: &mut ReviewPlan) {
    if Trust::of(saved, &plan.repo) == Trust::Trusted {
        return;
    }
    let added = saved.added(&plan.repo, plan.number);
    plan.isolated = true;
    plan.base = added.map_or_else(String::new, |a| a.pr.base_ref_name.clone());
    plan.url = added.map_or_else(String::new, |a| a.url.clone());
}
