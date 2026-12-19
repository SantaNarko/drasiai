# Code signing policy

Windows downloads of this project are built by GitHub Actions from the public source in this repository ([`.github/workflows/release.yml`](.github/workflows/release.yml)). Nothing is built or signed by hand.

When signing is set up, the release files are signed with: free code signing provided by [SignPath.io](https://about.signpath.io), certificate by [SignPath Foundation](https://signpath.org).

## Team

| Role | Who |
|---|---|
| Author, reviewer and approver | [Vakaris Jonas Jankauskas (@Vakajank-cy)](https://github.com/Vakajank-cy) |

Every signing request is approved by hand by the approver. All team members use two-factor authentication on GitHub and SignPath.

## Privacy

This program connects to the game server only to play with the friends you invite; it sends the nickname and the questions you type. It also checks GitHub for new versions. Nothing else is sent.
