# identity, signing, ignores and the basics are in modules/home-manager/programs/git.nix
{ ... }:

{
  programs = {
    git = {
      lfs = {
        enable = false;
        skipSmudge = true;
      };

      settings = {
        repack.usedeltabaseoffset = "true";
        help.autocorrect = 10; # 1 second warning to a typo'd command

        diff = {
          algorithm = "histogram"; # a much better diff
          colorMoved = "plain"; # show moved lines in a different color
          mnemonicprefix = true;
        };

        core.whitespace = "fix,-indent-with-non-tab,trailing-space,cr-at-eol";

        # nice quality of life improvements
        branch = {
          autosetupmerge = "true";

          # sorts branches so the newst ones by latest commit are at the top
          sort = "committerdate";
        };

        commit.verbose = true;

        pull = {
          # the default functionality is to push the current branch that i am on to the remote
          default = "current";

          # equivalent to --ff-only
          ff = "only";
        };

        # nicer diffing for merges
        merge = {
          stat = "true";
          conflictstyle = "zdiff3";
          tool = "meld";
        };

        rebase = {
          # https://andrewlock.net/working-with-stacked-branches-in-git-is-easier-with-update-refs/
          updateRefs = true;

          autoSquash = true;
          autoStash = true;
        };

        rerere = {
          enabled = true;
          autoupdate = true;
        };
      };
    };

    # pager / diff tool
    delta = {
      enable = true;
      enableGitIntegration = true;

      options = {
        navigate = true;
        side-by-side = true;
        line-numbers = true;
      };
    };
  };
}
