# 0011. A consent banner is left out, and not answered

- Status: accepted
- Date: 2026-12-27

## Context

Most sites with readers in Europe ask on the first visit whether they may keep track of their visitor. The question lies over the page, in its pictures and sometimes in its text, and in the way of what is to be clicked. webb is a first visitor each time ([consent.md](../design/consent.md)).

Tools that read pages for others get rid of it in one of two ways: they press a button in it, mostly the one that accepts, or they hide it.

## Decision

- webb leaves a consent banner out of what it gives of a page, by itself.
- It never answers one: it presses nothing in it, closes nothing, and writes no cookie that stands for an answer.
- A user answers by an action that names a button, or once in the window of `webb session login`.
- `consent_banners` keeps the banner in the page, and the answer names what was left out.

## Rationale

- To accept is a statement in law, and it is the user's to make. To refuse is one as well, and some sites take it for the choice to pay.
- webb hides nothing by itself ([ADR 0005](0005-honest-client.md)). The site sees a visitor who has not answered, which is true, and serves what it serves such a one.
- Whoever asks for a page wants the page. The banner is about the visit.

## Alternatives considered

- **Pressing "accept":** more pages would show all they have, and scripts of hundreds of companies would run in the user's name without a word from them.
- **Pressing "refuse":** closer to what most people want. It has no fixed place, takes several steps on many sites, and is a statement all the same.
- **Hiding it only when asked to:** the picture, the text and the actions of most pages would then be wrong until their user had found the option.
- **Blocking the platforms' scripts:** fast, and it needs a list of addresses that somebody keeps. A page that waits for the platform's answer would stay empty, and the site would be kept from asking.

## Consequences

- A page that shows itself only after an answer is a failure that says so.
- What only comes after an answer, such as a video in the place of a notice, is not there.
