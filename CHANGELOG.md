# Changelog

## [1.21.1](https://github.com/noamsto/aeye/compare/v1.21.0...v1.21.1) (2026-12-19)


### Bug Fixes

* **carousel:** create missing state dir before taking the reconcile lock ([#481](https://github.com/noamsto/aeye/issues/481)) ([581d53a](https://github.com/noamsto/aeye/commit/581d53a3d14e09852d2b9e190ee17a7febca33d6)), refs [#480](https://github.com/noamsto/aeye/issues/480)

## [1.21.0](https://github.com/noamsto/aeye/compare/v1.20.0...v1.21.0) (2026-12-15)


### Features

* **open:** start position, exit position and unseen count ([#474](https://github.com/noamsto/aeye/issues/474)) ([044eee9](https://github.com/noamsto/aeye/commit/044eee997558022b88993742b56a87bee2be23a3))

## [1.20.0](https://github.com/noamsto/aeye/compare/v1.19.0...v1.20.0) (2026-12-13)


### Features

* **clipboard:** copy images to the viewer's clipboard over ssh ([#471](https://github.com/noamsto/aeye/issues/471)) ([941b896](https://github.com/noamsto/aeye/commit/941b8969f9877796672b1ec7df91f7a7f2cf8216))
* **diagrams:** adapt hand-set fills to dark and light themes ([#472](https://github.com/noamsto/aeye/issues/472)) ([e64ec6d](https://github.com/noamsto/aeye/commit/e64ec6d23a75bf95c79cc5b64f354c15e091cc78))

## [1.19.0](https://github.com/noamsto/aeye/compare/v1.18.0...v1.19.0) (2026-12-13)


### Features

* **anim:** raise the frame rate of animated diagrams to 20 fps ([#467](https://github.com/noamsto/aeye/issues/467)) ([4038615](https://github.com/noamsto/aeye/commit/40386158c6b441a66f95f3287c3e3aac14ec0041))

## [1.18.0](https://github.com/noamsto/aeye/compare/v1.17.0...v1.18.0) (2026-12-10)


### Features

* **diagrams:** fork the Claude skill onto Sonnet ([#464](https://github.com/noamsto/aeye/issues/464)) ([a7d3117](https://github.com/noamsto/aeye/commit/a7d3117bc2d2ffb747642e83ad261e262d0dfbb7))

## [1.17.0](https://github.com/noamsto/aeye/compare/v1.16.1...v1.17.0) (2026-12-09)


### Features

* **carousel:** scale animation frames per loop with loop length ([#459](https://github.com/noamsto/aeye/issues/459)) ([e925048](https://github.com/noamsto/aeye/commit/e92504823041b59c7016783f5ec225c190da5d0f))


### Bug Fixes

* resolve own tmux pane by tty so split toggle never moves the wrong pane ([#452](https://github.com/noamsto/aeye/issues/452)) ([b3d82b7](https://github.com/noamsto/aeye/commit/b3d82b78c72fbfe09a6ac6ddb7e69a53b9fb1ba9))

## [1.16.1](https://github.com/noamsto/aeye/compare/v1.16.0...v1.16.1) (2026-12-06)


### Bug Fixes

* **zoom:** zoom stuck on a narrow strip after a mouse region click ([#446](https://github.com/noamsto/aeye/issues/446)) ([3f56ee1](https://github.com/noamsto/aeye/commit/3f56ee10805c9c6c4a230c8f507ad66853eb65c2))

## [1.16.0](https://github.com/noamsto/aeye/compare/v1.15.0...v1.16.0) (2026-12-05)


### Features

* **agy:** add Antigravity CLI adapter plugin and hookyard handlers ([#443](https://github.com/noamsto/aeye/issues/443)) ([955c714](https://github.com/noamsto/aeye/commit/955c714bb3bd1213e8071e7db3db0a92125bd521))

## [1.15.0](https://github.com/noamsto/aeye/compare/v1.14.2...v1.15.0) (2026-12-02)


### Features

* **gallery:** seamless same-name republish and play-once animations ([#439](https://github.com/noamsto/aeye/issues/439)) ([9f9a9f5](https://github.com/noamsto/aeye/commit/9f9a9f58fc799635bfb81631b649a9470f3f5511))

## [1.14.2](https://github.com/noamsto/aeye/compare/v1.14.1...v1.14.2) (2026-12-02)


### Bug Fixes

* **carousel:** play animations in mirrored sessions ([#433](https://github.com/noamsto/aeye/issues/433)) ([2cf0ec9](https://github.com/noamsto/aeye/commit/2cf0ec98e4b63b1e2fc994110623399eb68702c3))

## [1.14.1](https://github.com/noamsto/aeye/compare/v1.14.0...v1.14.1) (2026-12-01)


### Bug Fixes

* **carousel:** animate wide diagrams in tall or zoomed preview boxes ([#430](https://github.com/noamsto/aeye/issues/430)) ([2e7528a](https://github.com/noamsto/aeye/commit/2e7528a5f4926e0aabe3c5393e30e1f631d22d69))

## [1.14.0](https://github.com/noamsto/aeye/compare/v1.13.0...v1.14.0) (2026-11-29)


### Features

* **cursor:** install capture hooks through a hookyard manifest ([#426](https://github.com/noamsto/aeye/issues/426)) ([c1ac3da](https://github.com/noamsto/aeye/commit/c1ac3dabf356ca41d0e54c8cdefd3f950c15737a))

## [1.13.0](https://github.com/noamsto/aeye/compare/v1.12.1...v1.13.0) (2026-11-29)


### Features

* play SMIL and CSS keyframe SVG animations as kitty frames ([#423](https://github.com/noamsto/aeye/issues/423)) ([99089e1](https://github.com/noamsto/aeye/commit/99089e1bd2f3d280170a39a620426a9757f54bf8))

## [1.12.1](https://github.com/noamsto/aeye/compare/v1.12.0...v1.12.1) (2026-11-24)


### Bug Fixes

* **hooks:** copy legend sidecar beside hook-rendered diagrams ([#411](https://github.com/noamsto/aeye/issues/411)) ([3a8b12d](https://github.com/noamsto/aeye/commit/3a8b12d8264fa0fc23cd7ef317836e5ca28f8c43))

## [1.12.0](https://github.com/noamsto/aeye/compare/v1.11.4...v1.12.0) (2026-11-22)


### Features

* **carousel:** restore images after a tmux server restore ([#403](https://github.com/noamsto/aeye/issues/403)) ([628a87a](https://github.com/noamsto/aeye/commit/628a87a612246c6cf78284321337d00734278fe6))

## [1.11.4](https://github.com/noamsto/aeye/compare/v1.11.3...v1.11.4) (2026-11-13)


### Bug Fixes

* **ci:** make dependabot merges refresh release-please and stop release races ([#400](https://github.com/noamsto/aeye/issues/400)) ([82bc691](https://github.com/noamsto/aeye/commit/82bc69123989b1cc81f77e1abecd8d355786a58c))

## [1.11.3](https://github.com/noamsto/aeye/compare/v1.11.2...v1.11.3) (2026-11-12)


### Bug Fixes

* **gallery:** make TestResizeStormTranscodesOnlySettledSize deterministic ([#397](https://github.com/noamsto/aeye/issues/397)) ([6f92c4a](https://github.com/noamsto/aeye/commit/6f92c4a176eb5e1d12caefc9c0b4885660299319))

## [1.11.2](https://github.com/noamsto/aeye/compare/v1.11.1...v1.11.2) (2026-11-12)


### Bug Fixes

* **gallery:** keep animation on pan; add L legend overlay ([#388](https://github.com/noamsto/aeye/issues/388)) ([fab45ee](https://github.com/noamsto/aeye/commit/fab45eec3dd3b450e22655a883fb12728cf5adbc))
* **minimap:** recover the overlay after a transient thumbnail failure ([#384](https://github.com/noamsto/aeye/issues/384)) ([1b32729](https://github.com/noamsto/aeye/commit/1b327290c6ad71310d5700c7f13384047a2976b3))
* **render:** bound resvg memory and time through one helper ([#387](https://github.com/noamsto/aeye/issues/387)) ([406fa57](https://github.com/noamsto/aeye/commit/406fa57adec4f2f9f158a8b856aa78d7e420c481))
* **render:** cap resvg output size on the D2 render paths ([#382](https://github.com/noamsto/aeye/issues/382)) ([99becc1](https://github.com/noamsto/aeye/commit/99becc113c872ed8650d034bddfe0c866c77ccd7))
* **zoom:** straight alpha for zoomed frames and fall back on failed viewBox crop ([#383](https://github.com/noamsto/aeye/issues/383)) ([dbf7c88](https://github.com/noamsto/aeye/commit/dbf7c88b369ded00d7410c1ad3ff719fd0c1b002))

## [1.11.1](https://github.com/noamsto/aeye/compare/v1.11.0...v1.11.1) (2026-11-08)


### Bug Fixes

* **vector:** drop root width/height when cropping an SVG ([#377](https://github.com/noamsto/aeye/issues/377)) ([cd41db4](https://github.com/noamsto/aeye/commit/cd41db4c8e8b28444007644c25d70be8500d8b59))

## [1.11.0](https://github.com/noamsto/aeye/compare/v1.10.3...v1.11.0) (2026-11-04)


### Features

* **carousel:** animate diagrams with kitty frame loops ([#372](https://github.com/noamsto/aeye/issues/372)) ([8f9f47c](https://github.com/noamsto/aeye/commit/8f9f47c5f745772da8a92db8bdae3a98f88a8707))

## [1.10.3](https://github.com/noamsto/aeye/compare/v1.10.2...v1.10.3) (2026-10-26)


### Bug Fixes

* **carousel:** repaint in place on refresh instead of blanking every image ([#365](https://github.com/noamsto/aeye/issues/365)) ([61f1f76](https://github.com/noamsto/aeye/commit/61f1f76baa2c2a7992a064473e8da3dbcc8341da))
* **contrast:** a transparent fill must keep the theme label color ([#360](https://github.com/noamsto/aeye/issues/360)) ([beb98de](https://github.com/noamsto/aeye/commit/beb98debffe4f59e86df168d21f87b2af2d09bee))

## [1.10.2](https://github.com/noamsto/aeye/compare/v1.10.1...v1.10.2) (2026-10-18)


### Bug Fixes

* **zoom:** re-pack a recalled diagram crop when a re-render changes its aspect ([#356](https://github.com/noamsto/aeye/issues/356)) ([aadbc6f](https://github.com/noamsto/aeye/commit/aadbc6f0ac861f08bbd7c310cc72a5a17bf568d5))

## [1.10.1](https://github.com/noamsto/aeye/compare/v1.10.0...v1.10.1) (2026-10-15)


### Bug Fixes

* **carousel:** store the rest frame when zooming out to full ([#350](https://github.com/noamsto/aeye/issues/350)) ([42ec552](https://github.com/noamsto/aeye/commit/42ec5521688b0cd82f62c9454663a7f989ae9a24))
* **diagrams:** replace a diagram record in place on edit ([#339](https://github.com/noamsto/aeye/issues/339)) ([#344](https://github.com/noamsto/aeye/issues/344)) ([5b8bb69](https://github.com/noamsto/aeye/commit/5b8bb69aa063ce1d4df1a59e08eccb84a82fc9c0))
* **gallery:** fold the reload cache warm into the fill's rest pass ([#354](https://github.com/noamsto/aeye/issues/354)) ([57667f9](https://github.com/noamsto/aeye/commit/57667f90657e7b4baece555d4ccf3b8e02ce8e8f))
* **gallery:** re-kick sharp d2 render on settle and focus ([#342](https://github.com/noamsto/aeye/issues/342)) ([b6c3fec](https://github.com/noamsto/aeye/commit/b6c3fec9ec466ae87a8f736a017f249a5258ce99))

## [1.10.0](https://github.com/noamsto/aeye/compare/v1.9.0...v1.10.0) (2026-10-10)


### Features

* **carousel:** keep a diagram's zoom across .d2 edits ([#338](https://github.com/noamsto/aeye/issues/338)) ([03016d1](https://github.com/noamsto/aeye/commit/03016d1fe13e7afc041e6cc5f4711802646bfa74))

## [1.9.0](https://github.com/noamsto/aeye/compare/v1.8.0...v1.9.0) (2026-10-07)


### Features

* aeye flock-fd for portable manifest locking (macOS) ([#332](https://github.com/noamsto/aeye/issues/332)) ([41dca39](https://github.com/noamsto/aeye/commit/41dca3933b1235c7ff56e3bfd77c0ef6b0c9bfd3))
* aeye publish-diagram renders a .d2 into a pane's carousel ([#330](https://github.com/noamsto/aeye/issues/330)) ([ab9d5bf](https://github.com/noamsto/aeye/commit/ab9d5bf91573d2dde48262f23d54bcc2fa9ffb2e))

## [1.8.0](https://github.com/noamsto/aeye/compare/v1.7.0...v1.8.0) (2026-10-05)


### Features

* **skills:** single-source the diagrams skill and slim its core ([#317](https://github.com/noamsto/aeye/issues/317)) ([4ebf0c7](https://github.com/noamsto/aeye/commit/4ebf0c76a2bf91b2d31ad5420d5dcb7b3acef004))
* **viewer:** keep a diagram's remembered crop across a theme switch ([#321](https://github.com/noamsto/aeye/issues/321)) ([cda9b10](https://github.com/noamsto/aeye/commit/cda9b107a652b6404a4b3cf3dcff586a441acb96))


### Bug Fixes

* **viewer:** retry an undecodable carousel selection on the next reload ([#316](https://github.com/noamsto/aeye/issues/316)) ([3a427ae](https://github.com/noamsto/aeye/commit/3a427ae2ca5f9f894a5334a524afdca2341d600d))
* **viewer:** zoom follows the preview box after a resize ([#318](https://github.com/noamsto/aeye/issues/318)) ([6d2f593](https://github.com/noamsto/aeye/commit/6d2f593ba362d50387f60a6065a8bd98115128b3))


### Performance Improvements

* **viewer:** fill the thumbnail cache off the input loop ([#323](https://github.com/noamsto/aeye/issues/323)) ([711ed0b](https://github.com/noamsto/aeye/commit/711ed0b8e462253f14ec722c2820093e0fd675da))

## [1.7.0](https://github.com/noamsto/aeye/compare/v1.6.1...v1.7.0) (2026-10-04)


### Features

* **viewer:** close the carousel when its owning agent exits ([#312](https://github.com/noamsto/aeye/issues/312)) ([51dc856](https://github.com/noamsto/aeye/commit/51dc8567034c195b2450aa8f108fa3008ddd646d))

## [1.6.1](https://github.com/noamsto/aeye/compare/v1.6.0...v1.6.1) (2026-10-01)


### Bug Fixes

* **ci:** build before determinate-nixd fix hashes in dependabot-vendor-hash ([#308](https://github.com/noamsto/aeye/issues/308)) ([419ea93](https://github.com/noamsto/aeye/commit/419ea931a939e21f1d7f01ffb84f7900eed82085))
* **lint:** add default arm to mouse-wheel button switch for golangci-lint 2.14 ([#309](https://github.com/noamsto/aeye/issues/309)) ([01d3878](https://github.com/noamsto/aeye/commit/01d387891beaefc2a3d49c4d0a561734c73092e7)), closes [#307](https://github.com/noamsto/aeye/issues/307)

## [1.6.0](https://github.com/noamsto/aeye/compare/v1.5.0...v1.6.0) (2026-09-30)


### Features

* minimap viewport rectangle on the filmstrip thumb ([#299](https://github.com/noamsto/aeye/issues/299)) ([4a55e7f](https://github.com/noamsto/aeye/commit/4a55e7fdecffb0f38ca55bd6d0d4ccbbfca07fea))

## [1.5.0](https://github.com/noamsto/aeye/compare/v1.4.2...v1.5.0) (2026-09-30)


### Features

* remember zoom and pan per image ([#295](https://github.com/noamsto/aeye/issues/295)) ([c5b7d5e](https://github.com/noamsto/aeye/commit/c5b7d5ead3ea77f444762dfa93b84437641fa7ef))

## [1.4.2](https://github.com/noamsto/aeye/compare/v1.4.1...v1.4.2) (2026-09-30)


### Performance Improvements

* decode the selected image off the input path ([#286](https://github.com/noamsto/aeye/issues/286)) ([cb41a8e](https://github.com/noamsto/aeye/commit/cb41a8e2a31d3273c1c8ef58db55de986c79c125))

## [1.4.1](https://github.com/noamsto/aeye/compare/v1.4.0...v1.4.1) (2026-09-30)


### Bug Fixes

* stop re-rendering on idle poll ticks ([#282](https://github.com/noamsto/aeye/issues/282)) ([af24b3e](https://github.com/noamsto/aeye/commit/af24b3e475bb57e6a8d874c0b12c20acc8752041))

## [1.4.0](https://github.com/noamsto/aeye/compare/v1.3.0...v1.4.0) (2026-09-28)


### Features

* **tmux:** open the carousel as a float in a crew grid window ([#278](https://github.com/noamsto/aeye/issues/278)) ([2fe276c](https://github.com/noamsto/aeye/commit/2fe276cdf9a64e57c15b8a8915a80a7b14910329))

## [1.3.0](https://github.com/noamsto/aeye/compare/v1.2.1...v1.3.0) (2026-09-24)


### Features

* **render:** add aeye render for standalone D2 and Mermaid diagrams ([#274](https://github.com/noamsto/aeye/issues/274)) ([3e5a38f](https://github.com/noamsto/aeye/commit/3e5a38f3204a011a1453c117864ca7943c62a668))

## [1.2.1](https://github.com/noamsto/aeye/compare/v1.2.0...v1.2.1) (2026-09-24)


### Bug Fixes

* **diagrams:** contain adoption to the source dir ([#271](https://github.com/noamsto/aeye/issues/271)) ([#272](https://github.com/noamsto/aeye/issues/272)) ([d1809d7](https://github.com/noamsto/aeye/commit/d1809d75c744f742b0729c16a7600e06a6ceb5d0))

## [1.2.0](https://github.com/noamsto/aeye/compare/v1.1.0...v1.2.0) (2026-09-20)


### Features

* **pi:** migrate to hookyard build-mode handlers ([#267](https://github.com/noamsto/aeye/issues/267)) ([902829d](https://github.com/noamsto/aeye/commit/902829db66debc7a4f30b516ec9172c400d42919))

## [1.1.0](https://github.com/noamsto/aeye/compare/v1.0.2...v1.1.0) (2026-09-17)


### Features

* **viewer:** warn when a newer aeye is on PATH (restart hint) ([#260](https://github.com/noamsto/aeye/issues/260)) ([66ed62f](https://github.com/noamsto/aeye/commit/66ed62ff8ed3c7cfa1acf6165759e9811b178947))

## [1.0.2](https://github.com/noamsto/aeye/compare/v1.0.1...v1.0.2) (2026-09-15)


### Bug Fixes

* **gallery:** follow relay detection for the bridged frame policy ([#258](https://github.com/noamsto/aeye/issues/258)) ([af3a88d](https://github.com/noamsto/aeye/commit/af3a88d5eb2cf496e4ec359616602feabc1c3da4)), closes [#257](https://github.com/noamsto/aeye/issues/257)
* **zoom:** grow letterboxed axis into the box before shrinking crop ([#254](https://github.com/noamsto/aeye/issues/254)) ([5c187be](https://github.com/noamsto/aeye/commit/5c187bee8625ecc9ffdb2108b9ac3efd3d904625))

## [1.0.1](https://github.com/noamsto/aeye/compare/v1.0.0...v1.0.1) (2026-09-15)


### Bug Fixes

* **hooks:** defer post-tool registration to hookyard ([#251](https://github.com/noamsto/aeye/issues/251)) ([83991c4](https://github.com/noamsto/aeye/commit/83991c4155239644d23b7825ea0bb1cec995b408))

## [1.0.0](https://github.com/noamsto/aeye/compare/v0.19.0...v1.0.0) (2026-09-15)


### ⚠ BREAKING CHANGES

* **relay:** read OG_RELAY_GRAPHICS instead of LZTMUX_RELAY_GRAPHICS ([#249](https://github.com/noamsto/aeye/issues/249))

### Features

* **relay:** read OG_RELAY_GRAPHICS instead of LZTMUX_RELAY_GRAPHICS ([#249](https://github.com/noamsto/aeye/issues/249)) ([b44496a](https://github.com/noamsto/aeye/commit/b44496ae8d3392f945e1b890d1715166eaf1b69b))

## [0.19.0](https://github.com/noamsto/aeye/compare/v0.18.0...v0.19.0) (2026-09-12)


### Features

* **pi:** add pi capture adapter ([#246](https://github.com/noamsto/aeye/issues/246)) ([7f7f84d](https://github.com/noamsto/aeye/commit/7f7f84dc94f20cb9ba8f46c7d7b9943b4134776e))

## [0.18.0](https://github.com/noamsto/aeye/compare/v0.17.4...v0.18.0) (2026-09-10)


### Features

* **mouse:** click a diagram region to drill in ([#244](https://github.com/noamsto/aeye/issues/244)) ([70d0d41](https://github.com/noamsto/aeye/commit/70d0d413612d33d9c1f42fb52fe0af843d016466))

## [0.17.4](https://github.com/noamsto/aeye/compare/v0.17.3...v0.17.4) (2026-09-09)


### Bug Fixes

* **manifest:** stop a nested agent wiping the outer session's carousel ([#235](https://github.com/noamsto/aeye/issues/235)) ([7d2793f](https://github.com/noamsto/aeye/commit/7d2793f54766e373451d66aa22abc40a0d2225d4)), closes [#234](https://github.com/noamsto/aeye/issues/234)
* **relay:** allow the sixel raster backend when LZTMUX_RELAY_GRAPHICS advertises it ([#229](https://github.com/noamsto/aeye/issues/229)) ([a4291aa](https://github.com/noamsto/aeye/commit/a4291aadc43f1f6f66f4c4a0931f161ae36f12ef)), closes [#224](https://github.com/noamsto/aeye/issues/224)
* **zoom:** apply crop in symbols backend preview ([#230](https://github.com/noamsto/aeye/issues/230)) ([c48aeb5](https://github.com/noamsto/aeye/commit/c48aeb57a2d4c979041b6eeb640cade3c7eef5f6))


### Performance Improvements

* **gallery:** cache chafa symbols so View() does not re-fork ([#231](https://github.com/noamsto/aeye/issues/231)) ([deffb74](https://github.com/noamsto/aeye/commit/deffb747dfb71662bc92c5a5d6bb7ac2b94c5821))

## [0.17.3](https://github.com/noamsto/aeye/compare/v0.17.2...v0.17.3) (2026-09-08)


### Bug Fixes

* **zoom:** keep zooming after Tab-focusing a block ([#225](https://github.com/noamsto/aeye/issues/225)) ([209fc48](https://github.com/noamsto/aeye/commit/209fc4850637153760b3426e68666e84285a73b7))

## [0.17.2](https://github.com/noamsto/aeye/compare/v0.17.1...v0.17.2) (2026-09-07)


### Bug Fixes

* **ci:** read the release Go version from go.mod ([#222](https://github.com/noamsto/aeye/issues/222)) ([05ac03f](https://github.com/noamsto/aeye/commit/05ac03fb8f4826c59e0e5d2eada2b649b76da95a))

## [0.17.1](https://github.com/noamsto/aeye/compare/v0.17.0...v0.17.1) (2026-09-07)


### Bug Fixes

* **diagrams:** draw more diagrams — invite in the hook, detect var-built paths ([#220](https://github.com/noamsto/aeye/issues/220)) ([8529dac](https://github.com/noamsto/aeye/commit/8529dac2bd63be782c2c5def43f0e28223096a4e))


### Performance Improvements

* skip transmitView when the store set is unchanged ([#218](https://github.com/noamsto/aeye/issues/218)) ([#219](https://github.com/noamsto/aeye/issues/219)) ([5560113](https://github.com/noamsto/aeye/commit/55601137daef9e358b6be09c98ba69569aa0c4e3))

## [0.17.0](https://github.com/noamsto/aeye/compare/v0.16.3...v0.17.0) (2026-09-07)


### Features

* **cursor:** resume backfill from Cursor agent transcripts ([#216](https://github.com/noamsto/aeye/issues/216)) ([0689f65](https://github.com/noamsto/aeye/commit/0689f657af28932ab448fdefe83a628a99ce3efb))


### Bug Fixes

* **core:** anchor capture() regex so relative image paths aren't truncated ([#215](https://github.com/noamsto/aeye/issues/215)) ([768efe0](https://github.com/noamsto/aeye/commit/768efe0d635c1d6e55b32d0e86b3392e7c0f48f7)), closes [#213](https://github.com/noamsto/aeye/issues/213)
* pin truecolor profile for kitty placeholder backend ([#212](https://github.com/noamsto/aeye/issues/212)) ([8c94993](https://github.com/noamsto/aeye/commit/8c94993185ae725ab89e9b1d8d0b0a08f606bbb9)), closes [#211](https://github.com/noamsto/aeye/issues/211)

## [0.16.3](https://github.com/noamsto/aeye/compare/v0.16.2...v0.16.3) (2026-08-31)


### Bug Fixes

* **diagrams:** render .d2 files written with the Bash tool ([#203](https://github.com/noamsto/aeye/issues/203)) ([7ea566c](https://github.com/noamsto/aeye/commit/7ea566c7a854830887eca0e7d804aba11966f7df)), closes [#200](https://github.com/noamsto/aeye/issues/200)

## [0.16.2](https://github.com/noamsto/aeye/compare/v0.16.1...v0.16.2) (2026-08-10)


### Bug Fixes

* **manifest:** key the image manifest per tmux server, not by bare pane id ([#187](https://github.com/noamsto/aeye/issues/187)) ([1207d0d](https://github.com/noamsto/aeye/commit/1207d0d83d4c9851ee99b169b9e498b87460f664)), closes [#185](https://github.com/noamsto/aeye/issues/185)
* never choose sixel when output is relayed ([#186](https://github.com/noamsto/aeye/issues/186)) ([262ebb3](https://github.com/noamsto/aeye/commit/262ebb3086f776c3f6aba98a0166831a277b631e))

## [0.16.1](https://github.com/noamsto/aeye/compare/v0.16.0...v0.16.1) (2026-08-05)


### Bug Fixes

* **diagrams:** surface d2 compile errors to the writing session ([#181](https://github.com/noamsto/aeye/issues/181)) ([f2eb4ba](https://github.com/noamsto/aeye/commit/f2eb4ba91c521d24b0b3df967e7c2eff186b2e4d))

## [0.16.0](https://github.com/noamsto/aeye/compare/v0.15.1...v0.16.0) (2026-08-05)


### Features

* make a carousel safe to render on a foreign host's kitty store ([#178](https://github.com/noamsto/aeye/issues/178)) ([864ce9b](https://github.com/noamsto/aeye/commit/864ce9b6d6b911942a74d218f1d9b39c05902e30)), closes [#177](https://github.com/noamsto/aeye/issues/177)

## [0.15.1](https://github.com/noamsto/aeye/compare/v0.15.0...v0.15.1) (2026-08-03)


### Bug Fixes

* **carousel:** drop Claude-only branding from the TUI title ([#174](https://github.com/noamsto/aeye/issues/174)) ([c1c0323](https://github.com/noamsto/aeye/commit/c1c032347568c7cd57a78ea4e09ec877fc91ae72))
* **carousel:** pack the preview on first zoom-in ([#176](https://github.com/noamsto/aeye/issues/176)) ([81a10d6](https://github.com/noamsto/aeye/commit/81a10d6470cf3f78e11c4830e4a574039fe1d02c))

## [0.15.0](https://github.com/noamsto/aeye/compare/v0.14.2...v0.15.0) (2026-07-30)


### Features

* **cursor:** Cursor Agent capture adapter via hooks.json ([#157](https://github.com/noamsto/aeye/issues/157)) ([#168](https://github.com/noamsto/aeye/issues/168)) ([150976d](https://github.com/noamsto/aeye/commit/150976de07cc18c138a7b9b8f8f1f8b0368135af))

## [0.14.2](https://github.com/noamsto/aeye/compare/v0.14.1...v0.14.2) (2026-07-30)


### Bug Fixes

* **carousel:** gradual zoom and f fill/full toggle ([#166](https://github.com/noamsto/aeye/issues/166)) ([9b902a3](https://github.com/noamsto/aeye/commit/9b902a315e836c7e0ad4d2eb40668c9cf8e248a4))

## [0.14.1](https://github.com/noamsto/aeye/compare/v0.14.0...v0.14.1) (2026-07-29)


### Performance Improvements

* **carousel:** make panning ~15x cheaper per frame (raw RGBA, measured cell, coalesced drags) ([#163](https://github.com/noamsto/aeye/issues/163)) ([4097d2b](https://github.com/noamsto/aeye/commit/4097d2becfaf97808790d6706d8cb721a806ddfe))

## [0.14.0](https://github.com/noamsto/aeye/compare/v0.13.1...v0.14.0) (2026-07-28)


### Features

* **carousel:** fill the preview box instead of forcing 16:9 ([#154](https://github.com/noamsto/aeye/issues/154)) ([d05cf07](https://github.com/noamsto/aeye/commit/d05cf07ec18e69e7d2937c5b877fade0cac687e6)), closes [#153](https://github.com/noamsto/aeye/issues/153)


### Bug Fixes

* **diagrams:** suppress captured theme variants ([#156](https://github.com/noamsto/aeye/issues/156)) ([1f50b62](https://github.com/noamsto/aeye/commit/1f50b62cd129812cfb60b68ee5d57700308c4f52))

## [0.13.1](https://github.com/noamsto/aeye/compare/v0.13.0...v0.13.1) (2026-07-23)


### Bug Fixes

* **carousel:** namespace kitty image ids per pane to stop cross-window bleed ([#151](https://github.com/noamsto/aeye/issues/151)) ([3013263](https://github.com/noamsto/aeye/commit/301326314d8bef09d6d002654574bf6303b4e68c)), closes [#150](https://github.com/noamsto/aeye/issues/150)

## [0.13.0](https://github.com/noamsto/aeye/compare/v0.12.0...v0.13.0) (2026-07-22)


### Features

* **carousel:** width-aware split direction (side vs. bottom) ([#144](https://github.com/noamsto/aeye/issues/144)) ([#148](https://github.com/noamsto/aeye/issues/148)) ([437e35c](https://github.com/noamsto/aeye/commit/437e35c0ccde42ccaf80f9cfdfc71b3b697d58ca))

## [0.12.0](https://github.com/noamsto/aeye/compare/v0.11.0...v0.12.0) (2026-07-22)


### Features

* **viewer:** trace manifest owner decision to attribute carousel bleed ([#142](https://github.com/noamsto/aeye/issues/142)) ([4993339](https://github.com/noamsto/aeye/commit/49933397588bc7c17ffbfb6e0691d959d8248393))


### Bug Fixes

* **carousel:** don't let a second x delete the pending image early ([#141](https://github.com/noamsto/aeye/issues/141)) ([81046c4](https://github.com/noamsto/aeye/commit/81046c4f503bbb7300f5945c9782ff773c388b62))

## [0.11.0](https://github.com/noamsto/aeye/compare/v0.10.0...v0.11.0) (2026-07-20)


### Features

* **carousel:** delete image with x + undo window ([#137](https://github.com/noamsto/aeye/issues/137)) ([#138](https://github.com/noamsto/aeye/issues/138)) ([68d7920](https://github.com/noamsto/aeye/commit/68d7920e64c64838c93b7e6683ec05eac23e7a53))


### Bug Fixes

* **carousel:** scope Phase-2 response scan to cwd ([#139](https://github.com/noamsto/aeye/issues/139)) ([#140](https://github.com/noamsto/aeye/issues/140)) ([1a43461](https://github.com/noamsto/aeye/commit/1a43461d72ed1d55df9ab0856410743f1cde81be))
* **contrast:** re-ink labels on named-color fills, not just hex ([#136](https://github.com/noamsto/aeye/issues/136)) ([8f25a5c](https://github.com/noamsto/aeye/commit/8f25a5c33a5cf0e46e7d700161f0e19e0099e9c7))
* **diagram:** contrast labels on named/shorthand fills, not just hex ([#134](https://github.com/noamsto/aeye/issues/134)) ([967432a](https://github.com/noamsto/aeye/commit/967432a86c788d3b01ead923ac14ce7260f63804))

## [0.10.0](https://github.com/noamsto/aeye/compare/v0.9.1...v0.10.0) (2026-07-15)


### Features

* **codex:** Codex CLI adapter at parity with the Claude Code plugin ([#123](https://github.com/noamsto/aeye/issues/123)) ([465dc38](https://github.com/noamsto/aeye/commit/465dc3853758133bd49c4e097afe14817930fe2d))
* **viewer:** toggleable AEYE_DEBUG trace + 0x0 size guard ([#125](https://github.com/noamsto/aeye/issues/125)) ([#126](https://github.com/noamsto/aeye/issues/126)) ([9bf3c5c](https://github.com/noamsto/aeye/commit/9bf3c5c9601a60d2e27bfc455f60cbac406a3b81))


### Bug Fixes

* **carousel:** launcher env→tmux -e (grc regression) + 0x0 size recovery ([#125](https://github.com/noamsto/aeye/issues/125)) ([#127](https://github.com/noamsto/aeye/issues/127)) ([9eefa84](https://github.com/noamsto/aeye/commit/9eefa84687117de1097bb15cb712a6f8a6292ca5))
* **viewer:** ignore input until ready — zoom on an unsized pane panicked ([#129](https://github.com/noamsto/aeye/issues/129)) ([9de760d](https://github.com/noamsto/aeye/commit/9de760df672265fb74a56bea5fca21cfc681458f)), closes [#128](https://github.com/noamsto/aeye/issues/128)

## [0.9.1](https://github.com/noamsto/aeye/compare/v0.9.0...v0.9.1) (2026-07-12)


### Bug Fixes

* **carousel:** macOS hook portability + bleed/empty-box hardening ([#121](https://github.com/noamsto/aeye/issues/121)) ([86b110c](https://github.com/noamsto/aeye/commit/86b110cec95d68408a8c5690ced6e266317c3b3a))
* **claude-code:** don't leak GC sweep exit status from session-reset hook ([#119](https://github.com/noamsto/aeye/issues/119)) ([221209e](https://github.com/noamsto/aeye/commit/221209e3e4b6443f4e9588c63b8afd5d38d99b5e))

## [0.9.0](https://github.com/noamsto/aeye/compare/v0.8.0...v0.9.0) (2026-07-07)


### Features

* carousel follows tmux focus in kitty-pane mode (--reconcile) ([#101](https://github.com/noamsto/aeye/issues/101)) ([f982a0b](https://github.com/noamsto/aeye/commit/f982a0be5da1a34882989a89f6a5dadf1c7267cb))


### Bug Fixes

* **adapter:** engage carousel reconcile via KITTY_LISTEN_ON fallback ([#102](https://github.com/noamsto/aeye/issues/102)) ([9099ea6](https://github.com/noamsto/aeye/commit/9099ea69624502a073ea97fb0a8bb3a893546d0c))
* **adapter:** rebuild resumed manifest from transcript to stop session ghosting ([#108](https://github.com/noamsto/aeye/issues/108)) ([#109](https://github.com/noamsto/aeye/issues/109)) ([4cdd43d](https://github.com/noamsto/aeye/commit/4cdd43d29b2be31cfe3ededc3534cd20fed373d4))
* **adapter:** stop carousel bleed on reused tmux pane ids + GC stale manifests ([#95](https://github.com/noamsto/aeye/issues/95)) ([4a7ff8f](https://github.com/noamsto/aeye/commit/4a7ff8f75adab022abd947e49399d5baedb88d5d)), closes [#94](https://github.com/noamsto/aeye/issues/94)
* **adapter:** tolerate a stale KITTY_WINDOW_ID in kitty vsplit placement ([#105](https://github.com/noamsto/aeye/issues/105)) ([57418d1](https://github.com/noamsto/aeye/commit/57418d18c38eb15b5ed74b21392e8516a44b9882))
* **carousel:** launch hidden off-screen + seamless ctrl+hjkl ([#103](https://github.com/noamsto/aeye/issues/103)) ([#104](https://github.com/noamsto/aeye/issues/104)) ([1e16ab5](https://github.com/noamsto/aeye/commit/1e16ab5779e71c17cb91bebf8795357655d5ac3e))
* **diagrams:** suppress blank |md renders and prune superseded ones ([#93](https://github.com/noamsto/aeye/issues/93)) ([013d842](https://github.com/noamsto/aeye/commit/013d842ba42074e1d6310e240428589f8141782c)), closes [#92](https://github.com/noamsto/aeye/issues/92)
* **macos:** live d2 sharp render honors AEYE_D2_FONT_DIR ([#113](https://github.com/noamsto/aeye/issues/113)) ([f3b3298](https://github.com/noamsto/aeye/commit/f3b329848af53f2e273b996db6bedd26ff254412)), closes [#111](https://github.com/noamsto/aeye/issues/111)
* **macos:** open/open-folder/copy/drag use native macOS tools ([#112](https://github.com/noamsto/aeye/issues/112)) ([3726801](https://github.com/noamsto/aeye/commit/3726801a5b1921229da605445f7efb093298bb7c))

## [0.8.0](https://github.com/noamsto/aeye/compare/v0.7.1...v0.8.0) (2026-06-22)


### Features

* configurable kitty-pane launch mode (AEYE_HOST) ([#90](https://github.com/noamsto/aeye/issues/90)) ([#91](https://github.com/noamsto/aeye/issues/91)) ([999178e](https://github.com/noamsto/aeye/commit/999178e1275a1ade92ac97eada5bdebe6296ffec))
* drag the selected image out — native kitty OSC 72 + helper/clipboard fallback ([#86](https://github.com/noamsto/aeye/issues/86)) ([#87](https://github.com/noamsto/aeye/issues/87)) ([2740711](https://github.com/noamsto/aeye/commit/27407113810db5fb6ac1a8acda47471c75bb9eda))
* OSC 1337 rendering + iTerm2 launch mode ([#60](https://github.com/noamsto/aeye/issues/60)) ([#88](https://github.com/noamsto/aeye/issues/88)) ([729552d](https://github.com/noamsto/aeye/commit/729552db3ca8b4402c1b52c5ce88050c7d56d96c))

## [0.7.1](https://github.com/noamsto/aeye/compare/v0.7.0...v0.7.1) (2026-06-18)


### Bug Fixes

* derive version from the release-please manifest ([#84](https://github.com/noamsto/aeye/issues/84)) ([46ae772](https://github.com/noamsto/aeye/commit/46ae772f1779b85084173d5238e3d4b5f8d84077))

## [0.7.0](https://github.com/noamsto/aeye/compare/v0.6.0...v0.7.0) (2026-06-18)


### Features

* render diagrams in both themes, carousel picks per live theme ([#83](https://github.com/noamsto/aeye/issues/83)) ([c1016e7](https://github.com/noamsto/aeye/commit/c1016e72d10050897f4a630ba68908d040659b68))
* semantic role palette injected per theme ([#80](https://github.com/noamsto/aeye/issues/80)) ([d78a3fb](https://github.com/noamsto/aeye/commit/d78a3fb8c7e0c17469b3580d7f3f292b9553639c))

## [0.6.0](https://github.com/noamsto/aeye/compare/v0.5.0...v0.6.0) (2026-06-18)


### Features

* copy the current image to the clipboard with y ([#75](https://github.com/noamsto/aeye/issues/75)) ([5137c70](https://github.com/noamsto/aeye/commit/5137c70dae0a8bfd4b247a29684c77a3e49bf122))
* default diagram theme from detected terminal mode ([#77](https://github.com/noamsto/aeye/issues/77)) ([2f0457b](https://github.com/noamsto/aeye/commit/2f0457b5a9d527a549944e92d922a799bc4be665))
* warn at SessionStart when the diagram render deps are missing ([#72](https://github.com/noamsto/aeye/issues/72)) ([4822769](https://github.com/noamsto/aeye/commit/4822769e0c87761e217921b02b206f90768f3e08)), closes [#71](https://github.com/noamsto/aeye/issues/71)


### Bug Fixes

* contrast diagram labels at the graph level (shapes + edge labels) ([#79](https://github.com/noamsto/aeye/issues/79)) ([ecc5842](https://github.com/noamsto/aeye/commit/ecc5842391fdba35b4abfe2dd95c85f191c68274))
* keep theme text on themed child labels in contrast pass ([#74](https://github.com/noamsto/aeye/issues/74)) ([eceb1af](https://github.com/noamsto/aeye/commit/eceb1af2d4d8cb52f93c706a26a55f75e0f495bd))

## [0.5.0](https://github.com/noamsto/aeye/compare/v0.4.0...v0.5.0) (2026-06-17)


### Features

* **carousel:** caption diagrams by their .d2 name, not the hash ([#64](https://github.com/noamsto/aeye/issues/64)) ([d874bad](https://github.com/noamsto/aeye/commit/d874badd3150c0ad20e096ec8cc5f8fbee37a5fe))
* crisp sixel rendering on non-kitty terminals ([#60](https://github.com/noamsto/aeye/issues/60)) ([#66](https://github.com/noamsto/aeye/issues/66)) ([8fc9d61](https://github.com/noamsto/aeye/commit/8fc9d61a338e6baa78ecc9cbc82e9a02dd71466a))
* embed d2 as a library + kong CLI (drop the external d2 dep) ([#67](https://github.com/noamsto/aeye/issues/67)) ([fce2e10](https://github.com/noamsto/aeye/commit/fce2e10b6c61b17579267dddea50c04a34958b53))
* open the carousel under ghostty and wezterm (no tmux) ([#59](https://github.com/noamsto/aeye/issues/59)) ([05c5cb1](https://github.com/noamsto/aeye/commit/05c5cb1ac1878f2045cf4f1efb2bbc3d89dbcc22))


### Bug Fixes

* **diagrams:** make svg-contrast actually run; tighten the diagram skill ([#63](https://github.com/noamsto/aeye/issues/63)) ([df2dc9c](https://github.com/noamsto/aeye/commit/df2dc9c6f5f12b200dc6dcec3cd46fee88c784fd))
* **hooks:** make session-backfill.sh executable ([#56](https://github.com/noamsto/aeye/issues/56)) ([437594f](https://github.com/noamsto/aeye/commit/437594f2fc0828bc9dc38db4f9c92504e6179bb2))
* **viewer:** re-store images on settle so the carousel paints on launch ([#61](https://github.com/noamsto/aeye/issues/61)) ([#62](https://github.com/noamsto/aeye/issues/62)) ([c79349e](https://github.com/noamsto/aeye/commit/c79349ea63679b25734ba7315b49dcb03dc9d52a))

## [0.4.0](https://github.com/noamsto/aeye/compare/v0.3.0...v0.4.0) (2026-06-16)


### Features

* **hooks:** backfill image/diagram manifest on resume ([#44](https://github.com/noamsto/aeye/issues/44)) ([#52](https://github.com/noamsto/aeye/issues/52)) ([a4c1a6c](https://github.com/noamsto/aeye/commit/a4c1a6c7d51e50f48b68f3244e8859701d7dca40))

## [0.3.0](https://github.com/noamsto/aeye/compare/v0.2.0...v0.3.0) (2026-06-16)


### Features

* mouse support for the carousel viewer ([#48](https://github.com/noamsto/aeye/issues/48)) ([722a9b9](https://github.com/noamsto/aeye/commit/722a9b910ab785aa44bc2eeb60840276008f2101))


### Bug Fixes

* **adapter:** self-heal manifest on tmux pane-id reuse ([#37](https://github.com/noamsto/aeye/issues/37)) ([945c334](https://github.com/noamsto/aeye/commit/945c33417a7280e3ed5a25a880c9d1583bd88f82)), closes [#31](https://github.com/noamsto/aeye/issues/31)
* **diagrams:** warn on |md blocks that render blank in the carousel ([#46](https://github.com/noamsto/aeye/issues/46)) ([a21b87a](https://github.com/noamsto/aeye/commit/a21b87a1c1be5acab45050719dc45465186a9a7c))
* **regions:** stop attributing trailing &lt;mask&gt;/&lt;defs&gt; geometry to last object ([#50](https://github.com/noamsto/aeye/issues/50)) ([9c3c91c](https://github.com/noamsto/aeye/commit/9c3c91cbd691b2b647fc93c9ef5b3faec9d88803)), closes [#49](https://github.com/noamsto/aeye/issues/49)

## [0.2.0](https://github.com/noamsto/aeye/compare/v0.1.0...v0.2.0) (2026-06-15)


### Features

* **adapter:** reset image manifest on fresh SessionStart ([#25](https://github.com/noamsto/aeye/issues/25)) ([6654a57](https://github.com/noamsto/aeye/commit/6654a57154609099c43955d327e78f084c6cc20c))
* crisp vector zoom for D2 diagrams ([#10](https://github.com/noamsto/aeye/issues/10)) ([8b4fc59](https://github.com/noamsto/aeye/commit/8b4fc596a3f118473c84126ab5607690e39ca17c))
* **diagrams:** add on-demand d2 cheatsheet skill ([25b8dc0](https://github.com/noamsto/aeye/commit/25b8dc01eb95dfca8e589a43936b01725b09fe39))
* **diagrams:** auto-contrast label text against node fill ([#23](https://github.com/noamsto/aeye/issues/23)) ([a3a1293](https://github.com/noamsto/aeye/commit/a3a129364ce1a33c26a8c0df487fcb8175d0b962))
* **diagrams:** dedup, malformed-d2 logging, no-op when renderers absent ([d2255c1](https://github.com/noamsto/aeye/commit/d2255c1444d40228612a458c46b8c417901979eb))
* **diagrams:** host-gated SessionStart diagram guidance ([19e6e18](https://github.com/noamsto/aeye/commit/19e6e186b953acdc247fc8e110782c616b2e0cbd))
* **diagrams:** legible D2 text rendering — Phase 0 ([#8](https://github.com/noamsto/aeye/issues/8)) ([267cbff](https://github.com/noamsto/aeye/commit/267cbff529c8b287d9e1278e2ada21a1a21a31fc))
* **diagrams:** once-per-session carousel auto-open ([3bff2a0](https://github.com/noamsto/aeye/commit/3bff2a077b7f1a9a890562e8a6b4cbcbf82e365e))
* **diagrams:** render .d2 writes to png in the manifest ([73bb37d](https://github.com/noamsto/aeye/commit/73bb37dbbd58d7554fede185a215b75549f12092))
* **diagrams:** rich, beautiful, render-tested D2 authoring skill ([1977c53](https://github.com/noamsto/aeye/commit/1977c53c830ebb779ee900b809f1b0767c80506e))
* focus carousel pane on manual toggle ([#27](https://github.com/noamsto/aeye/issues/27)) ([c5c8c25](https://github.com/noamsto/aeye/commit/c5c8c2578bd13bc849522fe6c638c78f20d58aec))
* **gallery:** context-aware key legend ([#12](https://github.com/noamsto/aeye/issues/12)) ([2bed03f](https://github.com/noamsto/aeye/commit/2bed03fa21b9430426c2702eb5f7a74684bda7af))
* **gallery:** open at newest image, pin until first navigation ([d8be178](https://github.com/noamsto/aeye/commit/d8be1787200788c52032ce82417f0002249c0747))
* **gallery:** proactive carousel open + themed empty state ([#19](https://github.com/noamsto/aeye/issues/19)) ([da8f66d](https://github.com/noamsto/aeye/commit/da8f66d25f64ad23fc3c5588279224f4df83cfa0))
* **nix:** package the diagram hook with d2 + resvg bundled ([efd3005](https://github.com/noamsto/aeye/commit/efd30054776183dcb456ce4516e63f33b3881be6))
* **plugin:** register diagrams PostToolUse + SessionStart hooks ([2efcafe](https://github.com/noamsto/aeye/commit/2efcafe2ec503b01b77cc0c74eef55122b115fc6))
* **regions:** shift+tab from first group backs out to whole diagram ([0763660](https://github.com/noamsto/aeye/commit/07636601a8da3e634fade24680fc6a48a132b0b8))
* stamp git rev into build for version visibility ([e471297](https://github.com/noamsto/aeye/commit/e4712974dc9380b85f3d7f23f79a72ffc76d6503))
* step-group navigation for D2 diagrams ([#11](https://github.com/noamsto/aeye/issues/11)) ([62bd5f7](https://github.com/noamsto/aeye/commit/62bd5f7785fb8aae027ec2e9c5e36f88bf3c5d90))
* **toggle:** add --ensure-open (open-if-closed) mode ([e590726](https://github.com/noamsto/aeye/commit/e590726bc4b191634fcf861a3659f866445a362a))
* zoom + pan in the carousel (kitty) ([#9](https://github.com/noamsto/aeye/issues/9)) ([c9f6aa5](https://github.com/noamsto/aeye/commit/c9f6aa5b67e888edeca4116f028848b237b2ac2d))


### Bug Fixes

* **diagrams:** correct example labels, sketch-via-hook framing, ELK claim ([b93d9be](https://github.com/noamsto/aeye/commit/b93d9be551ecb10f8156d19409729b96d04272d8))
* **diagrams:** drill-down into styled nodes + flat-cost zoom re-render ([#26](https://github.com/noamsto/aeye/issues/26)) ([7a96b34](https://github.com/noamsto/aeye/commit/7a96b346e8846b1b235c867e5a020640661c3ade))
* **diagrams:** make renderer absence test deterministic ([5cd23e6](https://github.com/noamsto/aeye/commit/5cd23e60ed4c67f213055c19f63b429e4f578197))
* **gallery:** drop manifest entries that don't decode ([2687a38](https://github.com/noamsto/aeye/commit/2687a380dfa9e703f046743ac6604541107bb2d5))
* **gallery:** repaint after first transmit so images aren't blank until move ([#18](https://github.com/noamsto/aeye/issues/18)) ([49acf38](https://github.com/noamsto/aeye/commit/49acf38fee8e7926619a84e01257cd8974c8c36a))
* **plugin:** drop redundant hooks key from manifest ([#4](https://github.com/noamsto/aeye/issues/4)) ([7cc0464](https://github.com/noamsto/aeye/commit/7cc0464738c1a5dbff22cddfd9ef020d37760186))
* **readme:** commit demo video as a normal blob so it embeds ([#34](https://github.com/noamsto/aeye/issues/34)) ([7c7f7b7](https://github.com/noamsto/aeye/commit/7c7f7b7a2265507baf56fc9053703b64ca4e3f60))
* **toggle:** guard empty kitty placement array under set -u ([a3eb835](https://github.com/noamsto/aeye/commit/a3eb8355889ffcc6cbc00d62823d96e2bbf8e004))
* **toggle:** open carousel in Claude's window, not the active one ([ca869ae](https://github.com/noamsto/aeye/commit/ca869ae2fbc24108d945abf1437640046be633b2))
* **toggle:** open kitty carousel in Claude's window, not the active one ([28b60cf](https://github.com/noamsto/aeye/commit/28b60cf91dde17e55477abde2fd0711cb613a164))
* **viewer:** dedup manifest on read; make capture append-only ([#32](https://github.com/noamsto/aeye/issues/32)) ([0f645f0](https://github.com/noamsto/aeye/commit/0f645f0c5ce4ba9041c6a00a8dcef78e9d6da835))
* **zoom:** keep tall region tight instead of letterboxing off-center ([#17](https://github.com/noamsto/aeye/issues/17)) ([8c2f070](https://github.com/noamsto/aeye/commit/8c2f070213afc326039b0725008d5e9155791acd))
* **zoom:** magnify framed region in place instead of resetting to full diagram ([#21](https://github.com/noamsto/aeye/issues/21)) ([52f4617](https://github.com/noamsto/aeye/commit/52f4617fa31643004a9c9a3bcea929ea7f53d7f0))
