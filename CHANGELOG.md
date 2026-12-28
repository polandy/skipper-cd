# Changelog

## [0.47.2](https://github.com/polandy/skipper-cd/compare/v0.47.1...v0.47.2) (2026-12-28)


### Bug Fixes

* **nixos:** start no rebuild without a saved marker ([#756](https://github.com/polandy/skipper-cd/issues/756)) ([eb12420](https://github.com/polandy/skipper-cd/commit/eb124204c908c76a6c13050819bd3139308c5e12))

## [0.47.1](https://github.com/polandy/skipper-cd/compare/v0.47.0...v0.47.1) (2026-12-28)


### Bug Fixes

* **nixos:** record a rebuild's end across a systemd reload ([#754](https://github.com/polandy/skipper-cd/issues/754)) ([8c225a2](https://github.com/polandy/skipper-cd/commit/8c225a2d32974464dc2f7de4cce24dbc7bff307f))

## [0.47.0](https://github.com/polandy/skipper-cd/compare/v0.46.0...v0.47.0) (2026-12-28)


### Features

* **whatsnew:** release text, its reader, the check and the skill ([#735](https://github.com/polandy/skipper-cd/issues/735)) ([fc22a79](https://github.com/polandy/skipper-cd/commit/fc22a790ede06826b4a063a8a4e3bef49e21d13e))
* **whatsnew:** show once after an update what is new ([#741](https://github.com/polandy/skipper-cd/issues/741)) ([8df2677](https://github.com/polandy/skipper-cd/commit/8df267798701e1e6cb4734a26d5daa1c07d5ffd0))


### Bug Fixes

* **deploy:** a compose run one-off does not decide the health gate ([#737](https://github.com/polandy/skipper-cd/issues/737)) ([5dce23c](https://github.com/polandy/skipper-cd/commit/5dce23cb4c0cf7daa669214492922d71508863b8))
* **deploy:** a run that never reaches a stack drops its accepted retry ([#733](https://github.com/polandy/skipper-cd/issues/733)) ([12c05cb](https://github.com/polandy/skipper-cd/commit/12c05cb69f43839b6bcd5009c9645f5c0f01868c))
* **deploy:** an auto-loaded override that can move an image makes the update unclassifiable ([#732](https://github.com/polandy/skipper-cd/issues/732)) ([da8ae70](https://github.com/polandy/skipper-cd/commit/da8ae70931168ae5389a3186719e67d0934ce73b))
* **deploy:** build a rollout stack's services behind inactive profiles ([#750](https://github.com/polandy/skipper-cd/issues/750)) ([23f8ce3](https://github.com/polandy/skipper-cd/commit/23f8ce33a0e28e1d6fe5343aa7610f295ab2b74c))
* **deploy:** build a service that inherits build: through extends: ([#751](https://github.com/polandy/skipper-cd/issues/751)) ([52df0db](https://github.com/polandy/skipper-cd/commit/52df0db6ac5c695186b99b4f88e3756919b7160c))
* **deploy:** every changed or deleted input and every kind of build is deployed ([#728](https://github.com/polandy/skipper-cd/issues/728)) ([e996284](https://github.com/polandy/skipper-cd/commit/e99628489db746a7d5deba458d7c7dd292cf75b8))
* **deploy:** leave compose run one-offs out of the baseline and running-image reads ([#742](https://github.com/polandy/skipper-cd/issues/742)) ([30f3c40](https://github.com/polandy/skipper-cd/commit/30f3c40196cda702d129b4c2ea9a0309735d23b0))
* **deploy:** name a rollout stack's services in every whole-stack up ([#743](https://github.com/polandy/skipper-cd/issues/743)) ([dc0030f](https://github.com/polandy/skipper-cd/commit/dc0030f2068d552d88632618d49f64a12142e07e))
* **deploy:** raise the state file to version 5 so an older skipper refuses new holds ([#736](https://github.com/polandy/skipper-cd/issues/736)) ([c5d6576](https://github.com/polandy/skipper-cd/commit/c5d6576928559ebecc1371b60cbf7c8960da91c7))
* **deploy:** refuse a new version with several YAML documents in a compose file ([#738](https://github.com/polandy/skipper-cd/issues/738)) ([a9487b4](https://github.com/polandy/skipper-cd/commit/a9487b4bb79dd8d8ce770f3a56ae098cd66c2db7))
* **deploy:** repeat a NixOS rebuild that was cut off instead of reporting success ([#731](https://github.com/polandy/skipper-cd/issues/731)) ([4e50e6e](https://github.com/polandy/skipper-cd/commit/4e50e6ed6aa92c7cb6f5435eb32b037a3d53c9d5))
* **deploy:** rollback rule, dependency order and retry hold in every case ([#727](https://github.com/polandy/skipper-cd/issues/727)) ([2db1112](https://github.com/polandy/skipper-cd/commit/2db111203f649eb2095e3fb8d76e37843e2d776b))
* lose no event, message, update step or all-clear around a restart ([#746](https://github.com/polandy/skipper-cd/issues/746)) ([6c46f7a](https://github.com/polandy/skipper-cd/commit/6c46f7a1e0c75f87f31d991e244660326687a217))
* **mcp:** secrets are masked across lines, and long lines or large frames cut nothing off ([#747](https://github.com/polandy/skipper-cd/issues/747)) ([00cd97a](https://github.com/polandy/skipper-cd/commit/00cd97a4ef318c1334c7eb34f1edbd6cc350c6d8))
* never overwrite an unreadable state file or an ignored local file ([#744](https://github.com/polandy/skipper-cd/issues/744)) ([992e91b](https://github.com/polandy/skipper-cd/commit/992e91bc4b316e0b2d61da4e41cc3f06eec9f28f))
* **nixos:** a rebuild that never started or was stopped under a running skipper is not done ([#726](https://github.com/polandy/skipper-cd/issues/726)) ([6f9d6b2](https://github.com/polandy/skipper-cd/commit/6f9d6b2ae3e3dd8062d63be8eb89c92d2ad446db))
* **nixos:** report no false failure after an upgrade, and document upgrade and downgrade ([#752](https://github.com/polandy/skipper-cd/issues/752)) ([20f6b9d](https://github.com/polandy/skipper-cd/commit/20f6b9d4b0cde539a65bd4fc82f16570b53f6855))
* **rollout:** apply every change and never leave an old version running ([#729](https://github.com/polandy/skipper-cd/issues/729)) ([6433dff](https://github.com/polandy/skipper-cd/commit/6433dffed36dd72f99b86c5f9071f9394a47a848))
* **ui:** a press on an autosync switch is not lost when the list is redrawn ([#748](https://github.com/polandy/skipper-cd/issues/748)) ([3fa8fb1](https://github.com/polandy/skipper-cd/commit/3fa8fb12ba9dd6053106a3a0c3005392c2d955b2))
* **ui:** ask before a resume deploys, and mark drawers settled under reduced motion ([#734](https://github.com/polandy/skipper-cd/issues/734)) ([880e5d9](https://github.com/polandy/skipper-cd/commit/880e5d9bb5bd578b29746038287898badfeecef8))
* **ui:** close a dialog and clear its address in one step ([#739](https://github.com/polandy/skipper-cd/issues/739)) ([cbef1cf](https://github.com/polandy/skipper-cd/commit/cbef1cfeac6334a69ea3e92adb2d8061e3c59143))

## [0.46.0](https://github.com/polandy/skipper-cd/compare/v0.45.0...v0.46.0) (2026-12-26)


### Features

* **ui:** "Is it live?" for any commit ([#723](https://github.com/polandy/skipper-cd/issues/723)) ([838640c](https://github.com/polandy/skipper-cd/commit/838640cf3f2f4d575479d6ece35f86171067d1c3))
* **ui:** a push has its own page that answers "Is it live?" ([#719](https://github.com/polandy/skipper-cd/issues/719)) ([9338630](https://github.com/polandy/skipper-cd/commit/9338630984076264d319ee759c594abf2622da4d))
* **ui:** a stack opens as a page with Back; beside the list only on a wide screen ([#703](https://github.com/polandy/skipper-cd/issues/703)) ([a2fdb16](https://github.com/polandy/skipper-cd/commit/a2fdb16ffa99eb6c0df886b8cdadae46b65dd43a))
* **ui:** a stack's History holds each deploy's output and what changed ([#707](https://github.com/polandy/skipper-cd/issues/707)) ([63df1fc](https://github.com/polandy/skipper-cd/commit/63df1fc8d89c704f2b266ddf3a506921ee13f8f2))
* **ui:** Activity filters its deploys by answer: Problems, Waiting, Live ([#704](https://github.com/polandy/skipper-cd/issues/704)) ([4acf41a](https://github.com/polandy/skipper-cd/commit/4acf41ae7e16b2d2f9c4f9de5ef6fa8206ce3d1a))
* **ui:** Activity lists pushes, each with one answer ([#718](https://github.com/polandy/skipper-cd/issues/718)) ([99181b2](https://github.com/polandy/skipper-cd/commit/99181b29012458d9043866f06a75fe65b4ec1701))
* **ui:** each update says what it needs, with a steps view and a text to copy ([#720](https://github.com/polandy/skipper-cd/issues/720)) ([12f09ba](https://github.com/polandy/skipper-cd/commit/12f09ba92fc1ea301de4d6bb9fe52244c9d9583f))
* **ui:** Logs and Setup are tabs of the stack page ([#708](https://github.com/polandy/skipper-cd/issues/708)) ([a58085c](https://github.com/polandy/skipper-cd/commit/a58085c0887d885d3003f66f779c2a16b0f9d8e6))
* **ui:** one chip row and a Filter sheet above the lists on small screens ([#713](https://github.com/polandy/skipper-cd/issues/713)) ([6d4c948](https://github.com/polandy/skipper-cd/commit/6d4c9488f2ddcd5700499467e218b4281bb6ded3))
* **ui:** one view shows the difference between Git and what runs ([#709](https://github.com/polandy/skipper-cd/issues/709)) ([7d65a99](https://github.com/polandy/skipper-cd/commit/7d65a99289349d6dbae9ace41b7a1a8eae97d4d1))
* **ui:** read the notes, see the reading and every mark that a model wrote it ([#725](https://github.com/polandy/skipper-cd/issues/725)) ([2165d59](https://github.com/polandy/skipper-cd/commit/2165d5936675407776a4394c836d5e7c0ed7b7d1))
* **ui:** Stacks can filter by "Changed on host", and the stack page says which container differs ([#712](https://github.com/polandy/skipper-cd/issues/712)) ([d0d427b](https://github.com/polandy/skipper-cd/commit/d0d427b1bf9df2c54d017f1e99f08f65d243d7ea))
* **ui:** the stack page says what each service update needs ([#721](https://github.com/polandy/skipper-cd/issues/721)) ([bfaf13d](https://github.com/polandy/skipper-cd/commit/bfaf13d448e2a21c1b337842f18251e49baede7b))
* **ui:** Updates is the fifth tab ([#717](https://github.com/polandy/skipper-cd/issues/717)) ([0c5be6f](https://github.com/polandy/skipper-cd/commit/0c5be6f840e70474d4c534ee9e64a8d1116fafc0))
* **update-notes:** steps can be ticked off and the ticks are kept ([#724](https://github.com/polandy/skipper-cd/issues/724)) ([33b9142](https://github.com/polandy/skipper-cd/commit/33b914265fd0d26e6ffe627022790729fa59a923))


### Bug Fixes

* **ui:** a health poll leaves an unchanged version cell in place ([#714](https://github.com/polandy/skipper-cd/issues/714)) ([f6a6294](https://github.com/polandy/skipper-cd/commit/f6a6294ddfe15074ee1d23af5e628dd9a5028dd6))
* **ui:** an emptied group heading hands focus to the chip without scrolling ([#706](https://github.com/polandy/skipper-cd/issues/706)) ([f947825](https://github.com/polandy/skipper-cd/commit/f947825e7fb5adc2cba965efa8cf5613a5b5c3b9))
* **ui:** an unchanged stacks snapshot and a new app link no longer rebuild the open panel ([#716](https://github.com/polandy/skipper-cd/issues/716)) ([483aa02](https://github.com/polandy/skipper-cd/commit/483aa021c16aa0e7ba7f49b99314206f798c677e))
* **ui:** Enter and Space on a detail tab keep the focus on it ([#715](https://github.com/polandy/skipper-cd/issues/715)) ([01d9de6](https://github.com/polandy/skipper-cd/commit/01d9de6c92b6d3d7da44927d97527602c8612fc7))
* **ui:** the stack verdict no longer promises to undo differences that stay ([#710](https://github.com/polandy/skipper-cd/issues/710)) ([b7da753](https://github.com/polandy/skipper-cd/commit/b7da7539523266c823e55df954b91aa07d72251a))

## [0.45.0](https://github.com/polandy/skipper-cd/compare/v0.44.1...v0.45.0) (2026-12-25)


### Features

* **ui:** one line over the bottom page edge says when the connection is lost or a deploy is running ([#699](https://github.com/polandy/skipper-cd/issues/699)) ([720742b](https://github.com/polandy/skipper-cd/commit/720742b87427b23da1e17a3a6475036101c37d73))
* **ui:** the stack page leads with what happened, what it costs and what to do ([#702](https://github.com/polandy/skipper-cd/issues/702)) ([3aae66a](https://github.com/polandy/skipper-cd/commit/3aae66aec007ba2e3398e276b32dbac1b138a94a))
* **update-notes:** read notes one update at a time, ahead for majors and on request ([#701](https://github.com/polandy/skipper-cd/issues/701)) ([879d431](https://github.com/polandy/skipper-cd/commit/879d431e391b3ea9c261822a47fde1f778ff6351))

## [0.44.1](https://github.com/polandy/skipper-cd/compare/v0.44.0...v0.44.1) (2026-12-25)


### Bug Fixes

* **ui:** a re-render no longer drops a click on a Hosts drawer row ([#697](https://github.com/polandy/skipper-cd/issues/697)) ([a84a47d](https://github.com/polandy/skipper-cd/commit/a84a47d4b381abb716bddbf7ba92a84fbb88dca8))

## [0.44.0](https://github.com/polandy/skipper-cd/compare/v0.43.0...v0.44.0) (2026-12-25)


### Features

* **notify:** an update message says how big the step is and what skipper’s rules say ([#683](https://github.com/polandy/skipper-cd/issues/683)) ([f31045d](https://github.com/polandy/skipper-cd/commit/f31045d20cd59e2f1f33f546d031c19a9cfacba5))
* **ui:** Find looks for a stack or a commit from every page ([#684](https://github.com/polandy/skipper-cd/issues/684)) ([33a4ae2](https://github.com/polandy/skipper-cd/commit/33a4ae2cca0a6dd5af009dfbb545b35cc8df3cf3))
* **ui:** named tabs in the header and a bottom bar on small screens ([#679](https://github.com/polandy/skipper-cd/issues/679)) ([f474b4b](https://github.com/polandy/skipper-cd/commit/f474b4b6cc953504b6142452ed4f2642b9149ae0))
* **ui:** the header keeps three named controls: Hosts, Find and More ([#693](https://github.com/polandy/skipper-cd/issues/693)) ([8dd14a8](https://github.com/polandy/skipper-cd/commit/8dd14a854e0db05c0e04083426e59ed4bfd0e491))


### Bug Fixes

* **deploy:** follow symlinks when a rollback reads files at the base commit ([#690](https://github.com/polandy/skipper-cd/issues/690)) ([434c6bd](https://github.com/polandy/skipper-cd/commit/434c6bdc5f321b675e31ded777f75be334dee9c1))
* **deploy:** leave out an override behind a directory link the failed change added ([#692](https://github.com/polandy/skipper-cd/issues/692)) ([b3da179](https://github.com/polandy/skipper-cd/commit/b3da17998c5bb9532570aeca511ca5c4cdd2496b))
* **orphans:** flag the project a moved stack left in its repo dir ([#691](https://github.com/polandy/skipper-cd/issues/691)) ([d152cd2](https://github.com/polandy/skipper-cd/commit/d152cd2b9141374940357898aa9da1dc5ca4c973))
* **ui:** list a queued never-deployed stack with unhealthy containers under Needs you ([#689](https://github.com/polandy/skipper-cd/issues/689)) ([767e192](https://github.com/polandy/skipper-cd/commit/767e1928101e4fe41bd78e260d69546da448d4aa))
* **updatenotes:** a rebuild keeps the reading of the notes and its ticks ([#687](https://github.com/polandy/skipper-cd/issues/687)) ([86bd5fd](https://github.com/polandy/skipper-cd/commit/86bd5fdc8f2e40be153ce01f7b979c05c5fd41a3))
* **updatenotes:** leave a rate-limited host alone and let owed fetches take turns ([#688](https://github.com/polandy/skipper-cd/issues/688)) ([41da789](https://github.com/polandy/skipper-cd/commit/41da789496374093cdff2bfcf48d702d17e21e2e))

## [0.43.0](https://github.com/polandy/skipper-cd/compare/v0.42.0...v0.43.0) (2026-12-24)


### Features

* **api:** GET /api/v1/stacks/{stack}/pending returns the change a stack waits for ([#656](https://github.com/polandy/skipper-cd/issues/656)) ([aca4a41](https://github.com/polandy/skipper-cd/commit/aca4a418ba4b440f4e52b5f498ab3e915b548974))
* **api:** serve what each update needs and carry its word in the stacks state ([#671](https://github.com/polandy/skipper-cd/issues/671)) ([21f9413](https://github.com/polandy/skipper-cd/commit/21f94138d37e76a6482b4f49953fa8fe9a882513))
* **config:** cap the update check below a version per service ([#638](https://github.com/polandy/skipper-cd/issues/638)) ([9b09749](https://github.com/polandy/skipper-cd/commit/9b0974980ae730fb7a1aa606e2b81961a93cd2c4))
* **config:** ignore single update tags per service ([#633](https://github.com/polandy/skipper-cd/issues/633)) ([2d32d1e](https://github.com/polandy/skipper-cd/commit/2d32d1e7618452e329e1a1c8a9cc978de132f9ba))
* **config:** the update_notes section and a release_notes address per service ([#647](https://github.com/polandy/skipper-cd/issues/647)) ([81ecd22](https://github.com/polandy/skipper-cd/commit/81ecd22233471e4750b1b95e61b24bbf9b75c42f))
* **deploy:** keep the change a stack is waiting for, with its diff ([#634](https://github.com/polandy/skipper-cd/issues/634)) ([ec0df6d](https://github.com/polandy/skipper-cd/commit/ec0df6d8d97716ca36a7822722aa6ca2517aa762))
* **events:** a deploy event names its run and the pushed head ([#659](https://github.com/polandy/skipper-cd/issues/659)) ([928d3a2](https://github.com/polandy/skipper-cd/commit/928d3a217c5bcda831ad8ad757d8adfdca3476b5))
* **notify:** a message links to the affected stack in the UI ([#654](https://github.com/polandy/skipper-cd/issues/654)) ([b587958](https://github.com/polandy/skipper-cd/commit/b587958615e9359825c60c49e12acca4b1fdb049))
* **notify:** one message when a stack was changed on the host ([#657](https://github.com/polandy/skipper-cd/issues/657)) ([6879318](https://github.com/polandy/skipper-cd/commit/68793181ac97d9c3fa47f96c4df9be104da3861c))
* **notify:** release-notes link from the image's source label ([#640](https://github.com/polandy/skipper-cd/issues/640)) ([a54c0bd](https://github.com/polandy/skipper-cd/commit/a54c0bd2ecb146bc21762da68283ad087b84477f))
* **relnotes:** list the releases between two versions from a GitHub repository ([#660](https://github.com/polandy/skipper-cd/issues/660)) ([bc5bfc1](https://github.com/polandy/skipper-cd/commit/bc5bfc1c40d745e603e69f6f4d9ac1fd3517cce8))
* **relnotes:** read releases from GitLab, Gitea and Forgejo, and from a page per version ([#664](https://github.com/polandy/skipper-cd/issues/664)) ([8a3640a](https://github.com/polandy/skipper-cd/commit/8a3640a285f72fd2e5406c7ce8c1b49ef142df39))
* **ui:** a Stacks row says its state in one word and, in trouble, in one sentence ([#642](https://github.com/polandy/skipper-cd/issues/642)) ([013370a](https://github.com/polandy/skipper-cd/commit/013370a77e06a35485c975ec9db68ed6da9eea7d))
* **ui:** every stack state has a sentence, a cost and a next step ([#635](https://github.com/polandy/skipper-cd/issues/635)) ([0d14225](https://github.com/polandy/skipper-cd/commit/0d142252b5ea8aa0ef12f3e8fc88060a495b912b))
* **ui:** Now is the start page ([#672](https://github.com/polandy/skipper-cd/issues/672)) ([147b538](https://github.com/polandy/skipper-cd/commit/147b538bd980e1e2975e1e8688fffa3b7543ed55))
* **ui:** projects that run outside Git and the empty states are part of the one Stacks list ([#662](https://github.com/polandy/skipper-cd/issues/662)) ([07cc93a](https://github.com/polandy/skipper-cd/commit/07cc93a13b0ceec5adeaaa315008d951726c07a4))
* **ui:** Stacks groups by state, by host or not at all ([#646](https://github.com/polandy/skipper-cd/issues/646)) ([c09e418](https://github.com/polandy/skipper-cd/commit/c09e41895a6c1cb9c1d1f247b6eb1475ee618a7e))
* **ui:** Stacks groups fold, and the chip Last known joins the filter ([#653](https://github.com/polandy/skipper-cd/issues/653)) ([c4ccd26](https://github.com/polandy/skipper-cd/commit/c4ccd265ceb5f77a758fe2ebfb2b6af78828d13e))
* **ui:** Stacks is a seven-column table on a desktop and a two-line list on a phone ([#644](https://github.com/polandy/skipper-cd/issues/644)) ([cbe8aac](https://github.com/polandy/skipper-cd/commit/cbe8aac054f1ffc05dad4de49902610a7057e193))
* **ui:** the model and the piece for "Git and running", version against version ([#641](https://github.com/polandy/skipper-cd/issues/641)) ([6acd5bb](https://github.com/polandy/skipper-cd/commit/6acd5bb88ceea4fa207178451d58967fb1a3cd94))
* **ui:** the model and the pieces of the Now page ([#666](https://github.com/polandy/skipper-cd/issues/666)) ([7455493](https://github.com/polandy/skipper-cd/commit/7455493dde4835970d35a7ebaec09a52aa0f77db))
* **ui:** the model and the pieces of the Updates view ([#658](https://github.com/polandy/skipper-cd/issues/658)) ([f8f20b5](https://github.com/polandy/skipper-cd/commit/f8f20b55e9887a6ef26351c9c9062332ed31a918))
* **ui:** the model and the pieces that say what an update needs ([#678](https://github.com/polandy/skipper-cd/issues/678)) ([05aabbc](https://github.com/polandy/skipper-cd/commit/05aabbc76bd737db9f9287a39c810d5c526162e7))
* **ui:** the model that turns deploy events into pushes with one answer each ([#661](https://github.com/polandy/skipper-cd/issues/661)) ([b3af8ec](https://github.com/polandy/skipper-cd/commit/b3af8ecc6aa1874874ee38cf5ef01245c90d9d3e))
* **updatenotes:** build and keep one record per available update ([#667](https://github.com/polandy/skipper-cd/issues/667)) ([1b36d6f](https://github.com/polandy/skipper-cd/commit/1b36d6fc48d78bbc9a80704a157bdcdefbc761cd))
* **updatenotes:** extract steps from release notes with a model and keep only what the notes prove ([#675](https://github.com/polandy/skipper-cd/issues/675)) ([296c365](https://github.com/polandy/skipper-cd/commit/296c3656062343a124d0815a5196818756e27624))
* **updatenotes:** find upgrade words and the stack's own names in release notes ([#663](https://github.com/polandy/skipper-cd/issues/663)) ([a53c166](https://github.com/polandy/skipper-cd/commit/a53c16616be4c6bde7e46828fc6b53179401935e))
* **updatenotes:** say what an update needs by skipper's own rules ([#655](https://github.com/polandy/skipper-cd/issues/655)) ([4dd6b75](https://github.com/polandy/skipper-cd/commit/4dd6b758497d91be56e710cd0cd8b227d5a8767b))


### Bug Fixes

* **ci:** run the UI steps of the local gate for a rename out of a UI directory ([#645](https://github.com/polandy/skipper-cd/issues/645)) ([e0d5769](https://github.com/polandy/skipper-cd/commit/e0d576914d8a0433c5e647a044c6421a83820998))
* **deploy:** roll the whole stack back, override files included ([#670](https://github.com/polandy/skipper-cd/issues/670)) ([1c535dd](https://github.com/polandy/skipper-cd/commit/1c535dd7d27d90c9502e7f1a3ef769fb0e14a705))
* **orphans:** count an inactive stack's project dirs as managed ([#676](https://github.com/polandy/skipper-cd/issues/676)) ([bae9805](https://github.com/polandy/skipper-cd/commit/bae980571eedf87789f9c7c8539a9f59c63f1986))
* **ui:** date a last known or as of time from another day ([#677](https://github.com/polandy/skipper-cd/issues/677)) ([e7e5865](https://github.com/polandy/skipper-cd/commit/e7e586519bd8838853b3aec941d846ef309f1490))
* **ui:** keep the peer rows when a peers poll changes nothing ([#669](https://github.com/polandy/skipper-cd/issues/669)) ([29582c7](https://github.com/polandy/skipper-cd/commit/29582c7bc3999a61e58cebec0aceca2236b24374))
* **ui:** UBI2's tablet row matches its pixel baseline again ([#648](https://github.com/polandy/skipper-cd/issues/648)) ([a572900](https://github.com/polandy/skipper-cd/commit/a572900ab4baaa5cf6d4e8bb819a0245278acece))
* **updatecheck:** check for a rebuild when the tag list is too long to read ([#668](https://github.com/polandy/skipper-cd/issues/668)) ([5b103be](https://github.com/polandy/skipper-cd/commit/5b103be6bf650fa0a18ca6fee9ad3ab79badc9b8))

## [0.42.0](https://github.com/polandy/skipper-cd/compare/v0.41.0...v0.42.0) (2026-12-23)


### Features

* **llm:** a minimal client for an Ollama-compatible chat address ([#626](https://github.com/polandy/skipper-cd/issues/626)) ([73fcf76](https://github.com/polandy/skipper-cd/commit/73fcf76be1403e3fb24a3a3a364597ad0febbc1d))
* **ui:** one state per stack, from one function ([#627](https://github.com/polandy/skipper-cd/issues/627)) ([b0bcec9](https://github.com/polandy/skipper-cd/commit/b0bcec9ca2ce973e72dba52c205b3693320ef98d))
* **ui:** show patch, minor and major updates and failed checks ([#630](https://github.com/polandy/skipper-cd/issues/630)) ([5bb62f6](https://github.com/polandy/skipper-cd/commit/5bb62f67531ea46b44574cf535fe718ed86e3f0d))


### Bug Fixes

* **deploy:** no false deviation for a failed version that skipper left running ([#631](https://github.com/polandy/skipper-cd/issues/631)) ([441b2b6](https://github.com/polandy/skipper-cd/commit/441b2b6ac6dc320a79fcf10410f83ec4aa72a377))

## [0.41.0](https://github.com/polandy/skipper-cd/compare/v0.40.0...v0.41.0) (2026-12-23)


### Features

* **api:** decide whether a commit is live from the stacks it touched ([#603](https://github.com/polandy/skipper-cd/issues/603)) ([6c012c7](https://github.com/polandy/skipper-cd/commit/6c012c7023b0ae7494133bab5f902ff901e0d256))
* **api:** GET /api/v1/commits/{sha} says whether a commit is live ([#610](https://github.com/polandy/skipper-cd/issues/610)) ([596842d](https://github.com/polandy/skipper-cd/commit/596842d561dac74ac75ba78c474f1d75384e2727))
* **deploy:** publish which commit each stack runs and how the last run ended ([#601](https://github.com/polandy/skipper-cd/issues/601)) ([fc8def5](https://github.com/polandy/skipper-cd/commit/fc8def5a022126910398237e3ab30d68d36090cf))
* **deploy:** record what was applied as a per-service baseline in state.yaml ([#611](https://github.com/polandy/skipper-cd/issues/611)) ([7316d87](https://github.com/polandy/skipper-cd/commit/7316d87e5954e7cfcdfa18db5d8bb5796d644b92))
* **deviation:** check every health poll, with config keys and a metric ([#618](https://github.com/polandy/skipper-cd/issues/618)) ([0a20328](https://github.com/polandy/skipper-cd/commit/0a20328d7073417d6124968a13c2f6665f063899))
* **deviation:** compare running containers with the recorded baseline ([#615](https://github.com/polandy/skipper-cd/issues/615)) ([f408d36](https://github.com/polandy/skipper-cd/commit/f408d36b0a5cca0502f23d5ddb25dc2d9c5fe8ba))
* **health:** read what each container is and allow a headless poll pace ([#606](https://github.com/polandy/skipper-cd/issues/606)) ([598891e](https://github.com/polandy/skipper-cd/commit/598891e72ab6cf568a5685ef329dd655a4dc57fb))
* **hooks:** tell deploy hooks what is being deployed ([#622](https://github.com/polandy/skipper-cd/issues/622)) ([30d2168](https://github.com/polandy/skipper-cd/commit/30d2168ae8146e8b8f41709ed7e5281e0abe5948))
* **mcp:** skipper_commit answers whether a commit is live ([#613](https://github.com/polandy/skipper-cd/issues/613)) ([d5a3ac1](https://github.com/polandy/skipper-cd/commit/d5a3ac10545ba41bc3dc490686426638bd9f70d8))
* **mcp:** skipper_explain says when a stack was changed on the host ([#620](https://github.com/polandy/skipper-cd/issues/620)) ([9a4ca05](https://github.com/polandy/skipper-cd/commit/9a4ca05af7613ed2d28ca6a1a68696d8bf5a91aa))
* **notify:** report a lasting git sync outage and its end ([#599](https://github.com/polandy/skipper-cd/issues/599)) ([4ac32ce](https://github.com/polandy/skipper-cd/commit/4ac32ce401cbfc130d6fab8a9d516b3551d68938))
* **roster:** a stack entry names its rollback policy, self-heal and dependencies ([#604](https://github.com/polandy/skipper-cd/issues/604)) ([e593afc](https://github.com/polandy/skipper-cd/commit/e593afc96c49c92ae25cbc6eefa1c3a79176d134))
* **ui:** an orphaned project shows the command that removes it ([#619](https://github.com/polandy/skipper-cd/issues/619)) ([54443a5](https://github.com/polandy/skipper-cd/commit/54443a51d9c52c02126cbf4cbf997ae9c379dd88))
* **ui:** Pause all asks first and leaves a banner on every page ([#612](https://github.com/polandy/skipper-cd/issues/612)) ([0c21158](https://github.com/polandy/skipper-cd/commit/0c2115810bd1e1e0cc126501044ebe1b0d8689bc))
* **ui:** pausing one stack can be undone at once, resuming with a waiting change asks ([#616](https://github.com/polandy/skipper-cd/issues/616)) ([eae38a9](https://github.com/polandy/skipper-cd/commit/eae38a99439bd49da08beb49d324388d60ebbf24))
* **ui:** Retry once asks first and says what will happen ([#608](https://github.com/polandy/skipper-cd/issues/608)) ([1882e9c](https://github.com/polandy/skipper-cd/commit/1882e9c659a5998f85c73cc6e5d7a453135539a7))
* **ui:** the Deploys search finds a commit among the loaded deploys ([#605](https://github.com/polandy/skipper-cd/issues/605)) ([a828d98](https://github.com/polandy/skipper-cd/commit/a828d981e3ccecb96aeb396902334b8b63efe57e))
* **ui:** the log view folds repeated lines ([#609](https://github.com/polandy/skipper-cd/issues/609)) ([0e58a72](https://github.com/polandy/skipper-cd/commit/0e58a7225d7029c250fb69701066a1119430872d))
* **ui:** the log view opens on problems ([#614](https://github.com/polandy/skipper-cd/issues/614)) ([37bc490](https://github.com/polandy/skipper-cd/commit/37bc490e80b99e6dbf7470f6bb5fc17ec81d20a2))
* **ui:** the Stacks search is always visible and the list can be sorted ([#623](https://github.com/polandy/skipper-cd/issues/623)) ([2950a3d](https://github.com/polandy/skipper-cd/commit/2950a3d20ad962705798e51c1492362f28906453))
* **ui:** the Stacks view filters by state with counted chips ([#621](https://github.com/polandy/skipper-cd/issues/621)) ([bf54033](https://github.com/polandy/skipper-cd/commit/bf540339402924192d9ed24c93df5601bc18a006))
* **updatecheck:** keep the last result when a check fails and say so ([#625](https://github.com/polandy/skipper-cd/issues/625)) ([d74a963](https://github.com/polandy/skipper-cd/commit/d74a963af6ac3342cf6d4ea363b322b1b9d6d424))
* **updatecheck:** report the applicable update and the major version separately ([#598](https://github.com/polandy/skipper-cd/issues/598)) ([4319022](https://github.com/polandy/skipper-cd/commit/4319022ea1adb68c115124964c2705ade40610cb))


### Bug Fixes

* **ui:** a deploy whose stack is unhealthy now says "deployed, not healthy" ([#617](https://github.com/polandy/skipper-cd/issues/617)) ([15ffe37](https://github.com/polandy/skipper-cd/commit/15ffe373e7bcc2b3524a146b743f03f7e40af1c3))
* **ui:** the attention popover stays inside the screen on a phone ([#597](https://github.com/polandy/skipper-cd/issues/597)) ([7bd13f7](https://github.com/polandy/skipper-cd/commit/7bd13f7fcd5e97bb629537d1064528680b4ee480))
* **ui:** wrap container logs by default, open them full screen on a phone, 44 px touch controls ([#602](https://github.com/polandy/skipper-cd/issues/602)) ([efe9947](https://github.com/polandy/skipper-cd/commit/efe9947eeaa8450984cf41e02529c29afe4b4f43))

## [0.40.0](https://github.com/polandy/skipper-cd/compare/v0.39.1...v0.40.0) (2026-12-23)


### Features

* **metrics:** export git sync health and recover from a stale index lock ([#568](https://github.com/polandy/skipper-cd/issues/568)) ([0493a2f](https://github.com/polandy/skipper-cd/commit/0493a2fb93175e7c120c25440f65232c39369dec))
* **notify:** a target can subscribe to removed stacks ([#595](https://github.com/polandy/skipper-cd/issues/595)) ([9a6a8b3](https://github.com/polandy/skipper-cd/commit/9a6a8b37dfcbfd0fdeba8d40af98083198c990e9))
* **ui:** a stack that keeps healing says so ([#589](https://github.com/polandy/skipper-cd/issues/589)) ([af239ba](https://github.com/polandy/skipper-cd/commit/af239bafd7999a5d248fca85b6a8e15eff340ac2))


### Bug Fixes

* **deploy:** mask a triple-quoted secret value on every line ([#571](https://github.com/polandy/skipper-cd/issues/571)) ([f6afa10](https://github.com/polandy/skipper-cd/commit/f6afa108034b7596f0a54e086c5bd866303bafe4))
* **deploy:** mask secret-keyed values in every published diff ([#563](https://github.com/polandy/skipper-cd/issues/563)) ([af9e7df](https://github.com/polandy/skipper-cd/commit/af9e7df190f746aa3086cab97c8de789308e5178))
* **deploy:** rollback removes services the failed version added ([#577](https://github.com/polandy/skipper-cd/issues/577)) ([5c08ff0](https://github.com/polandy/skipper-cd/commit/5c08ff017a5eafc2972d074f83c058ff0466c955))
* **log:** keep compose warnings of repeated status reads out of the log ([#580](https://github.com/polandy/skipper-cd/issues/580)) ([87c8ad5](https://github.com/polandy/skipper-cd/commit/87c8ad54da2b9bd3c6854054056e31fe8f70c4fa))
* **log:** log a deferred deploy at info once, not on every run ([#579](https://github.com/polandy/skipper-cd/issues/579)) ([e84eb9b](https://github.com/polandy/skipper-cd/commit/e84eb9ba947a092b1edbba333cddda460d18c8fd))
* **peers:** refuse redirects in the peer snapshot and audit poller ([#565](https://github.com/polandy/skipper-cd/issues/565)) ([a040147](https://github.com/polandy/skipper-cd/commit/a040147ab1f1c5cf27aed511b729efe966ba0331))
* **redact:** a broken env file never shows its faulty line in a deploy error ([#569](https://github.com/polandy/skipper-cd/issues/569)) ([b40fc85](https://github.com/polandy/skipper-cd/commit/b40fc85d8ac2b486c7fc3dc604b4ac59084b1368))
* **ui:** a peer's unhealthy stack leads its host's rows ([#585](https://github.com/polandy/skipper-cd/issues/585)) ([dbe9307](https://github.com/polandy/skipper-cd/commit/dbe9307e8ec1c7e05c8f577feb9c4aecdc71879c))
* **ui:** a peer's unhealthy stack raises the same alarm ([#588](https://github.com/polandy/skipper-cd/issues/588)) ([c7c158b](https://github.com/polandy/skipper-cd/commit/c7c158b811c7b8dee4e537ae0b59a94d3a5a38f8))
* **ui:** no sideways scroll and a reachable close button at 320 px ([#596](https://github.com/polandy/skipper-cd/issues/596)) ([6555a14](https://github.com/polandy/skipper-cd/commit/6555a1436f2f1fa16eb680acb4014cb0d11d3d1c))
* **ui:** the header count keeps a held stack after a day ([#582](https://github.com/polandy/skipper-cd/issues/582)) ([3c7f7c9](https://github.com/polandy/skipper-cd/commit/3c7f7c9a15bc777ab2ffb16e5c653c2f4e74bac8))
* **ui:** the installed app keeps clear of the notch, the status bar and the home indicator ([#594](https://github.com/polandy/skipper-cd/issues/594)) ([56e7ac8](https://github.com/polandy/skipper-cd/commit/56e7ac87ab38bc23328973a2b00768606d69c243))
* **ui:** the roster puts trouble first ([#581](https://github.com/polandy/skipper-cd/issues/581)) ([d02be07](https://github.com/polandy/skipper-cd/commit/d02be0774327def449481b09b488cd37185e741c))
* **updatecheck:** stop three wrong update results ([#578](https://github.com/polandy/skipper-cd/issues/578)) ([85a982b](https://github.com/polandy/skipper-cd/commit/85a982b9b043dec960b298761fb5194060056a00))

## [0.39.1](https://github.com/polandy/skipper-cd/compare/v0.39.0...v0.39.1) (2026-12-22)


### Bug Fixes

* **deploy:** recreate a stack whose own network changed and never pass a crash loop as healthy ([#557](https://github.com/polandy/skipper-cd/issues/557)) ([137663f](https://github.com/polandy/skipper-cd/commit/137663f3828d2d9cbc80061feee229710b728b6e))
* **logs:** kill the whole process group when a log stream is cancelled ([#560](https://github.com/polandy/skipper-cd/issues/560)) ([c8cd815](https://github.com/polandy/skipper-cd/commit/c8cd8151a3b274290c326aa9f9f85bf107d05488))
* **selfheal:** stop self-heal on shutdown before the next stack and cancel a stuck heal ([#559](https://github.com/polandy/skipper-cd/issues/559)) ([6130fa2](https://github.com/polandy/skipper-cd/commit/6130fa2847d03304ca122adc32815d0ddb6f4ec7))
* **ui:** bound UI-triggered deploy runs and refuse peer proxy redirects ([#561](https://github.com/polandy/skipper-cd/issues/561)) ([1a3dfac](https://github.com/polandy/skipper-cd/commit/1a3dfac11217f9501cba451860ca6b7ac507a615))

## [0.39.0](https://github.com/polandy/skipper-cd/compare/v0.38.0...v0.39.0) (2026-12-22)


### Features

* **state:** record stacks whose failed version was left running ([#550](https://github.com/polandy/skipper-cd/issues/550)) ([7ff81ab](https://github.com/polandy/skipper-cd/commit/7ff81ab7267344543a7ce57b343d7925234896fe))


### Bug Fixes

* **command:** kill a timed-out command together with its children ([#554](https://github.com/polandy/skipper-cd/issues/554)) ([cef7ac2](https://github.com/polandy/skipper-cd/commit/cef7ac2ebf0f2264c23a644f8939a19f7354f7ed))
* **logging:** drop the self-heal message keys nothing logs ([#555](https://github.com/polandy/skipper-cd/issues/555)) ([42af7a1](https://github.com/polandy/skipper-cd/commit/42af7a1a3544ca3dfa44ba5753204ce760133f86))
* **reconcile:** drain a reconcile-started deploy and stop a cancelled run cleanly ([#556](https://github.com/polandy/skipper-cd/issues/556)) ([f676af9](https://github.com/polandy/skipper-cd/commit/f676af9665df6de80f0d1a19b741f82dfcccf62a))
* **selfheal:** leave a version alone whose rollback was skipped ([#552](https://github.com/polandy/skipper-cd/issues/552)) ([4dcaf60](https://github.com/polandy/skipper-cd/commit/4dcaf60f4e23ff92aa9576ab9ad02ef1a46964fa))

## [0.38.0](https://github.com/polandy/skipper-cd/compare/v0.37.1...v0.38.0) (2026-12-21)


### Features

* **ui:** design system slice S1, wording and empty states ([#531](https://github.com/polandy/skipper-cd/issues/531)) ([4fe6c57](https://github.com/polandy/skipper-cd/commit/4fe6c5750b4bbbfb34b01340b20f4111b290346b))
* **ui:** design system slice S10, one .notice[data-tone] and classified tooltips ([#540](https://github.com/polandy/skipper-cd/issues/540)) ([2c22dad](https://github.com/polandy/skipper-cd/commit/2c22dada6014cb6f1752ac91d7f672b19c47eb99))
* **ui:** design system slice S11, eyebrow, host chip and icon registry ([#541](https://github.com/polandy/skipper-cd/issues/541)) ([68482bf](https://github.com/polandy/skipper-cd/commit/68482bfddb309f1d72d2d8a8c5a49c3feb7db2a5))
* **ui:** design system slice S12, enforcement on ([#542](https://github.com/polandy/skipper-cd/issues/542)) ([00fb84e](https://github.com/polandy/skipper-cd/commit/00fb84e3af11e0beaf43952d2c6f63a1a4d352cc))
* **ui:** design system slice S2, two -text tokens and the contrast test ([#532](https://github.com/polandy/skipper-cd/issues/532)) ([91b9953](https://github.com/polandy/skipper-cd/commit/91b9953eec274fbadf71100e2f009d3d8fdc7a17))
* **ui:** design system slice S3, one status and one health colour map ([#533](https://github.com/polandy/skipper-cd/issues/533)) ([ec4d644](https://github.com/polandy/skipper-cd/commit/ec4d644b1eec33b09a4471286e472c075055a981))
* **ui:** design system slice S4, token layer and the report-mode token check ([#534](https://github.com/polandy/skipper-cd/issues/534)) ([b1a2d63](https://github.com/polandy/skipper-cd/commit/b1a2d632c3e4f3085cfcf9c5e7e8af2313a4548c))
* **ui:** design system slice S5, shadows, z-index, transitions and reduced motion as tokens ([#535](https://github.com/polandy/skipper-cd/issues/535)) ([10499c3](https://github.com/polandy/skipper-cd/commit/10499c3a9b593a9760b6f7bece2d4d8c4d7b105b))
* **ui:** design system slice S6, apply the radius scale ([#536](https://github.com/polandy/skipper-cd/issues/536)) ([3ac3b83](https://github.com/polandy/skipper-cd/commit/3ac3b8381fccd69a82ee63bc226e0f8c2ea4ef3b))
* **ui:** design system slice S7, apply the type scale ([#537](https://github.com/polandy/skipper-cd/issues/537)) ([cc74305](https://github.com/polandy/skipper-cd/commit/cc74305e596a6026df140843f557a4f981ca5626))
* **ui:** design system slice S8, apply the spacing scale ([#538](https://github.com/polandy/skipper-cd/issues/538)) ([49f4b26](https://github.com/polandy/skipper-cd/commit/49f4b26263281fb21222f5e543e82957802dc23e))
* **ui:** design system slice S9, one .btn with variants, dismiss and focus ([#539](https://github.com/polandy/skipper-cd/issues/539)) ([799f3cd](https://github.com/polandy/skipper-cd/commit/799f3cd703f525242a6d8a692affaedd309f8546))


### Bug Fixes

* **deploy:** rollback also restores the stack's env_files and vars_file ([#527](https://github.com/polandy/skipper-cd/issues/527)) ([8164620](https://github.com/polandy/skipper-cd/commit/8164620afbca14a7f7a4a1c9bdccb15b78911250))
* **e2e:** read both host chips in one call and refresh the autosync drawer baseline ([#543](https://github.com/polandy/skipper-cd/issues/543)) ([05e2235](https://github.com/polandy/skipper-cd/commit/05e2235ef3433b291d2b19993238f2c5094acfac))
* **notify:** offer ntfy release notes as a view action, not a Click header ([#549](https://github.com/polandy/skipper-cd/issues/549)) ([1fe540d](https://github.com/polandy/skipper-cd/commit/1fe540db75f226b14006ce61fd47c360c450a87f))

## [0.37.1](https://github.com/polandy/skipper-cd/compare/v0.37.0...v0.37.1) (2026-12-12)


### Bug Fixes

* **deploy:** run compose reads with the stack env_files ([#522](https://github.com/polandy/skipper-cd/issues/522)) ([997f142](https://github.com/polandy/skipper-cd/commit/997f142b3c8b3a3ed853a4abfb097b7ecad32736))

## [0.37.0](https://github.com/polandy/skipper-cd/compare/v0.36.0...v0.37.0) (2026-12-03)


### Features

* **mcp:** add skipper-mcp, a read-only MCP server for debugging deploys ([#478](https://github.com/polandy/skipper-cd/issues/478)) ([3eeea74](https://github.com/polandy/skipper-cd/commit/3eeea74a5dca2ebbc1e536f90c540f46c3008094))
* **mcp:** explain, metrics, peer hosts and the NixOS module ([#483](https://github.com/polandy/skipper-cd/issues/483)) ([ff89969](https://github.com/polandy/skipper-cd/commit/ff899690dda3a3a77042cce3dd85d010e97e0120))
* **mcp:** logs, container logs, resources and the debug-stack prompt ([#481](https://github.com/polandy/skipper-cd/issues/481)) ([2b25bdf](https://github.com/polandy/skipper-cd/commit/2b25bdf3de3397ceb2b51148043fad76c4c4f87f))
* **mcp:** skipper_retry and skipper_autosync behind --allow-mutations ([#486](https://github.com/polandy/skipper-cd/issues/486)) ([e9c5030](https://github.com/polandy/skipper-cd/commit/e9c503047c7c3485cb82075535d083672443be65))
* **state:** versioned state.yaml, repo-relative hash keys, explicit state_dir ([#492](https://github.com/polandy/skipper-cd/issues/492)) ([202d943](https://github.com/polandy/skipper-cd/commit/202d943c734b7597e10fb461798fdbaeff82d8ee))


### Bug Fixes

* bound SSE stream writes, warn on an open UI, bind metrics to listen_address, report hung deploys ([#493](https://github.com/polandy/skipper-cd/issues/493)) ([62d6215](https://github.com/polandy/skipper-cd/commit/62d62157078635db9ce47dc9374863cdb81a8a43))
* **deploy:** a shutdown during a deploy stores no hold, still cleans up the canary and settles only after a converge ([#490](https://github.com/polandy/skipper-cd/issues/490)) ([eb71a93](https://github.com/polandy/skipper-cd/commit/eb71a933dcdbe42019a31b1c3f5e0259c3b7a5c7))
* **e2e-ui:** launch one Chromium per test so a browser crash cannot take the worker's next tests, and read the UBI2 layout atomically ([#501](https://github.com/polandy/skipper-cd/issues/501)) ([9e471ec](https://github.com/polandy/skipper-cd/commit/9e471ecca8295b697389e363d68fbe61de5116fb))
* **nixos:** back off a failing rebuild, rebuild on deleted nix files, read the unit state with systemctl show ([#497](https://github.com/polandy/skipper-cd/issues/497)) ([59f4c38](https://github.com/polandy/skipper-cd/commit/59f4c38cb51074d535e3781d600b60e5f451e68b))
* roll back or name already-switched services on a later canary failure, pin only path build contexts, hash include/extends files and harden small review findings ([#498](https://github.com/polandy/skipper-cd/issues/498)) ([db0bc22](https://github.com/polandy/skipper-cd/commit/db0bc223c3bd09c44905ffddd42bfde0c89ec37f))
* **ui:** a reopened deploy stream no longer repeats every deploy row ([#489](https://github.com/polandy/skipper-cd/issues/489)) ([9bfbb2a](https://github.com/polandy/skipper-cd/commit/9bfbb2a7d53eca14d0345601a35559ee17067a91))
* **ui:** detail panel icon actions, palette in the options menu, options button, a11y and autosync hint ([#496](https://github.com/polandy/skipper-cd/issues/496)) ([579a94c](https://github.com/polandy/skipper-cd/commit/579a94cdd9d56610343ca0da7da6ebaae1d1110e))
* **ui:** light-theme contrast, tablet version chip, one Attention badge ([#495](https://github.com/polandy/skipper-cd/issues/495)) ([96101ca](https://github.com/polandy/skipper-cd/commit/96101ca3d5c6b8ae413039d812b0d691018c7717))
* **ui:** retry button in the deploy detail; orphans and disabled stacks move to the Stacks view ([#491](https://github.com/polandy/skipper-cd/issues/491)) ([2706708](https://github.com/polandy/skipper-cd/commit/2706708d151810b5a57cce381fcbab986343332c))
* **ui:** robust storage, error states and quieter icons ([#494](https://github.com/polandy/skipper-cd/issues/494)) ([203a54a](https://github.com/polandy/skipper-cd/commit/203a54a007ddb7bb5e0591c30286fc671458e3a4))

## [0.36.0](https://github.com/polandy/skipper-cd/compare/v0.35.0...v0.36.0) (2026-11-24)


### Features

* **deploy:** gate rollback by the image update level (rollback: patch_only) ([#470](https://github.com/polandy/skipper-cd/issues/470)) ([cafd1dc](https://github.com/polandy/skipper-cd/commit/cafd1dcc6da823e9ba525636e28ed1b262ae0f5d))
* **deploy:** warn about image references without a digest ([#471](https://github.com/polandy/skipper-cd/issues/471)) ([aee03f6](https://github.com/polandy/skipper-cd/commit/aee03f6684283a5f8b65201dc2b0f8364a2a3d38))
* **ui:** add the rollout badge and services panel to the Stacks detail ([#466](https://github.com/polandy/skipper-cd/issues/466)) ([c509252](https://github.com/polandy/skipper-cd/commit/c50925282525955571e6569817b99413a87ca346))


### Bug Fixes

* **deploy:** guard skipper timeouts against the compose healthcheck budget ([#472](https://github.com/polandy/skipper-cd/issues/472)) ([7cf75a9](https://github.com/polandy/skipper-cd/commit/7cf75a975752341dde6b2e8da1e2445167a8fb6a))
* **preview:** keep the smoke offline and read its async results from the event stream ([#462](https://github.com/polandy/skipper-cd/issues/462)) ([c39b661](https://github.com/polandy/skipper-cd/commit/c39b661d02e9d09e0fae4a368d9671d1855e7238))

## [0.35.0](https://github.com/polandy/skipper-cd/compare/v0.34.0...v0.35.0) (2026-11-20)


### Features

* **notify:** send a run's successes as one digest message ([#452](https://github.com/polandy/skipper-cd/issues/452)) ([517c12f](https://github.com/polandy/skipper-cd/commit/517c12f3d7b5b6a4b0db387c0e9d3cc30420ec7f))
* **ui:** link the open Stacks detail through the URL hash ([#451](https://github.com/polandy/skipper-cd/issues/451)) ([c26dc83](https://github.com/polandy/skipper-cd/commit/c26dc83a686e8e6dbbf19990bea9f89c1b71c7a0))
* **ui:** name a rollback retry in the deploy detail, not on the row ([#457](https://github.com/polandy/skipper-cd/issues/457)) ([e30826a](https://github.com/polandy/skipper-cd/commit/e30826ab3d37cdbe9f496adc06f272617e5c5c42))
* **ui:** re-render an open detail on a live health, stacks, hookrun or deploy event ([#450](https://github.com/polandy/skipper-cd/issues/450)) ([9ce5743](https://github.com/polandy/skipper-cd/commit/9ce5743446ab51f53066a1e07e9f68caa5131b70))
* **ui:** show the detail panel as a full-screen sheet on a phone ([#449](https://github.com/polandy/skipper-cd/issues/449)) ([348f03d](https://github.com/polandy/skipper-cd/commit/348f03df55076294baddc93991b821af409e10be))
* **ui:** show the detail panel beside the list on wide screens ([#448](https://github.com/polandy/skipper-cd/issues/448)) ([bc3242e](https://github.com/polandy/skipper-cd/commit/bc3242eab291a8e5e7d460ab33fe7d44657cd14a))
* **ui:** show the rolled service as a sub-label on a deploying row ([#443](https://github.com/polandy/skipper-cd/issues/443)) ([120707c](https://github.com/polandy/skipper-cd/commit/120707ca7b0266a05b3adea6d80e12f57717297f))

## [0.34.0](https://github.com/polandy/skipper-cd/compare/v0.33.0...v0.34.0) (2026-11-20)


### Features

* **deploy:** own the readiness wait and derive its budget from the healthcheck ([#439](https://github.com/polandy/skipper-cd/issues/439)) ([094fc25](https://github.com/polandy/skipper-cd/commit/094fc25ce8c6028dbfb5982bf87f4f20678c5e34))


### Bug Fixes

* **health:** inspect containers with {{.ID}} and report an unread container as unknown ([#436](https://github.com/polandy/skipper-cd/issues/436)) ([d74dd2a](https://github.com/polandy/skipper-cd/commit/d74dd2a2a6956f9709cf945f6e731a540ec63037))
* **nixos:** treat an activation with failed units as applied, not as a failed rebuild ([#438](https://github.com/polandy/skipper-cd/issues/438)) ([b1ab46a](https://github.com/polandy/skipper-cd/commit/b1ab46a2f76b45d5f176edcabdd61acd3a277647))

## [0.33.0](https://github.com/polandy/skipper-cd/compare/v0.32.0...v0.33.0) (2026-11-19)


### Features

* **metrics:** export the running run's start and failed state saves (OPS-12) ([#413](https://github.com/polandy/skipper-cd/issues/413)) ([cc58028](https://github.com/polandy/skipper-cd/commit/cc580281b3f5c3935a563221715f746f7cc61de2))


### Bug Fixes

* **config:** warn when a deploy_health_check timeout reaches command_timeout_seconds (OPS-2) ([#409](https://github.com/polandy/skipper-cd/issues/409)) ([1cf30f7](https://github.com/polandy/skipper-cd/commit/1cf30f7a62dc8b354e00359bf2aa4266843a8909))
* **deploy:** save state after each stack (OPS-1) ([#404](https://github.com/polandy/skipper-cd/issues/404)) ([e562fea](https://github.com/polandy/skipper-cd/commit/e562feaa0963e41197d8dc8d0d989d1e0d366a3b))
* **e2e:** remove every temp dir the tests and scripts create ([#410](https://github.com/polandy/skipper-cd/issues/410)) ([9ade92c](https://github.com/polandy/skipper-cd/commit/9ade92c9764692351e5b28fe515a72b25bad9a1e))
* **events:** close a lagging SSE subscriber instead of dropping its events (ARC-5) ([#414](https://github.com/polandy/skipper-cd/issues/414)) ([4be61ed](https://github.com/polandy/skipper-cd/commit/4be61ed28dbfeb297b8010538e50fa95061993a2))
* **nixos:** bound the rebuild unit's runtime with nixos_rebuild.timeout_seconds (OPS-3) ([#418](https://github.com/polandy/skipper-cd/issues/418)) ([21d542b](https://github.com/polandy/skipper-cd/commit/21d542b81e2e6d7083413a74fa75ebf6d0f26a04))
* **nix:** tighten the service sandbox without nixos_rebuild and honour stateDir (OPS-9, OPS-10) ([#412](https://github.com/polandy/skipper-cd/issues/412)) ([c8e24bf](https://github.com/polandy/skipper-cd/commit/c8e24bfc06b5f38b52ea299aa0631b2b52adb431))
* **security:** mask secrets in deploy errors, diffs and the UI log (OPS-5, E28) ([#420](https://github.com/polandy/skipper-cd/issues/420)) ([eecdd85](https://github.com/polandy/skipper-cd/commit/eecdd85cfc6d174d48b82036ecc98f95c84c9a80))
* **ui:** 44px touch targets, drawer close buttons, Show-all state (UX-6, UX-7, UX-17) ([#407](https://github.com/polandy/skipper-cd/issues/407)) ([03dd893](https://github.com/polandy/skipper-cd/commit/03dd893c7258b14fc1b2fb8cc21f6ec63ff051d0))
* **ui:** follow the OS light/dark preference and keep the toggle on mobile (UX-4, UX-5) ([#406](https://github.com/polandy/skipper-cd/issues/406)) ([ead9e77](https://github.com/polandy/skipper-cd/commit/ead9e77173f55bab39781a40edea4af8065edd89))
* **ui:** give the detail tab strips the ARIA tabs pattern (UX-2, UX-15) ([#403](https://github.com/polandy/skipper-cd/issues/403)) ([42f082e](https://github.com/polandy/skipper-cd/commit/42f082e0c1b535a3550a24542ca3589524b8ebfb))
* **ui:** open and close the row detail by keyboard (UX-1, UX-3) ([#405](https://github.com/polandy/skipper-cd/issues/405)) ([ff9cfc8](https://github.com/polandy/skipper-cd/commit/ff9cfc8a7692c131de9ebb864eeb5f2dac74bb0f))
* **ui:** show why a held-change retry was refused (UX-8) ([#401](https://github.com/polandy/skipper-cd/issues/401)) ([b3da120](https://github.com/polandy/skipper-cd/commit/b3da1200df9b4dea0cea227543d34ee08b53b047))
* **ui:** spell out an unreachable host's state in the Hosts drawer (UX-9) ([#408](https://github.com/polandy/skipper-cd/issues/408)) ([05362be](https://github.com/polandy/skipper-cd/commit/05362be9a551bd085eb3c4924e89916ebe3d47d7))

## [0.32.0](https://github.com/polandy/skipper-cd/compare/v0.31.2...v0.32.0) (2026-11-18)


### Features

* **ui:** fold routine deploys and add day separators ([#400](https://github.com/polandy/skipper-cd/issues/400)) ([2f09911](https://github.com/polandy/skipper-cd/commit/2f09911433d29de5f7c42fcf7d6954a4301b1764))
* **ui:** open a stack's detail panel from the Stacks view ([#394](https://github.com/polandy/skipper-cd/issues/394)) ([04c7dfb](https://github.com/polandy/skipper-cd/commit/04c7dfb7efb0854629ebbfa6fa385be5b6606d49))
* **ui:** slim deploy rows to the Stacks row pattern ([#399](https://github.com/polandy/skipper-cd/issues/399)) ([ca1b41b](https://github.com/polandy/skipper-cd/commit/ca1b41b8886b113801dc700dc76a3858cecc3d19))


### Bug Fixes

* **ui:** make the deploy diff and error box readable ([#396](https://github.com/polandy/skipper-cd/issues/396)) ([5b5d4bf](https://github.com/polandy/skipper-cd/commit/5b5d4bf26a874d83bef339f42754cd697802dd52))

## [0.31.2](https://github.com/polandy/skipper-cd/compare/v0.31.1...v0.31.2) (2026-11-17)


### Bug Fixes

* **ui:** keep the roster status cell whole on a live deploy event ([#390](https://github.com/polandy/skipper-cd/issues/390)) ([af52a9a](https://github.com/polandy/skipper-cd/commit/af52a9a0212ad6a435bafc739e6d99236596549a))

## [0.31.1](https://github.com/polandy/skipper-cd/compare/v0.31.0...v0.31.1) (2026-11-12)


### Bug Fixes

* **health:** read every stack's container state in two docker calls ([#384](https://github.com/polandy/skipper-cd/issues/384)) ([4eb53e6](https://github.com/polandy/skipper-cd/commit/4eb53e6fe7aff8e11cea8d5d8fe418bfecc7cbf8))

## [0.31.0](https://github.com/polandy/skipper-cd/compare/v0.30.0...v0.31.0) (2026-11-12)


### Features

* **notify:** compact deploy notifications and an ntfy format ([#382](https://github.com/polandy/skipper-cd/issues/382)) ([c037233](https://github.com/polandy/skipper-cd/commit/c03723397ca1b7cf5fc6e46dd525cd02463d57d3))

## [0.30.0](https://github.com/polandy/skipper-cd/compare/v0.29.2...v0.30.0) (2026-11-08)


### Features

* **ui:** add a strict CSP and security headers, an allowed_hosts Host check and listen_address ([#379](https://github.com/polandy/skipper-cd/issues/379)) ([24abb10](https://github.com/polandy/skipper-cd/commit/24abb108872b776105b32c883a2a4fd0e7a6ab3f))
* **ui:** draw a small-size ship mark for the favicon and PWA icons ([#372](https://github.com/polandy/skipper-cd/issues/372)) ([7dc28ea](https://github.com/polandy/skipper-cd/commit/7dc28eaa31f28e56af68de056702db0f64e17f22))


### Bug Fixes

* **deploy:** converge to the recorded version when a revert releases a hold ([#378](https://github.com/polandy/skipper-cd/issues/378)) ([26f73f9](https://github.com/polandy/skipper-cd/commit/26f73f9cfd7330d305a0d7399f1f05b38199c1a4))
* **deploy:** read only regular, size-capped repo files and validate env keys ([#370](https://github.com/polandy/skipper-cd/issues/370)) ([e267e9b](https://github.com/polandy/skipper-cd/commit/e267e9b64321b9fb112300946e4fe65f7859ccee))
* **git:** keep the clone owner-only and mask env-file values in diffs ([#381](https://github.com/polandy/skipper-cd/issues/381)) ([b6fa6a1](https://github.com/polandy/skipper-cd/commit/b6fa6a11586544cedbe4a488e9de4be0e149b7d8))
* **icons:** never follow symlinks for repo icons and sandbox icon responses ([#367](https://github.com/polandy/skipper-cd/issues/367)) ([aef66cf](https://github.com/polandy/skipper-cd/commit/aef66cf0da5d32cb0f4eda285d51d7ef1900b765))
* **registry:** bound requests and keep pagination and token realm on the registry ([#371](https://github.com/polandy/skipper-cd/issues/371)) ([6633d6e](https://github.com/polandy/skipper-cd/commit/6633d6ee81f61d6ba79bf7c0c671fd796c9d8de7))
* small hardening across notify, peers, server, health, fsatomic and compose argv ([#380](https://github.com/polandy/skipper-cd/issues/380)) ([d46ea85](https://github.com/polandy/skipper-cd/commit/d46ea85af407e524b97ae2d248329fad2746b9d4))
* **ui:** escape unknown statuses in status badges and reason chips ([#369](https://github.com/polandy/skipper-cd/issues/369)) ([512d9bc](https://github.com/polandy/skipper-cd/commit/512d9bc1a6e9c1dc887ca0949ffc282a2ec80e13))
* **ui:** play a deploy row's entrance once (fixes flaky UAS4) ([#373](https://github.com/polandy/skipper-cd/issues/373)) ([19401f8](https://github.com/polandy/skipper-cd/commit/19401f8f0d86a417dc7f5916366e3e4a87b25922))

## [0.29.2](https://github.com/polandy/skipper-cd/compare/v0.29.1...v0.29.2) (2026-11-06)


### Bug Fixes

* **selfheal:** heal the recorded version, never a pending change ([#365](https://github.com/polandy/skipper-cd/issues/365)) ([f5efe4c](https://github.com/polandy/skipper-cd/commit/f5efe4cc6e2716478f0733d6469b874a80dd280a))

## [0.29.1](https://github.com/polandy/skipper-cd/compare/v0.29.0...v0.29.1) (2026-11-06)


### Bug Fixes

* **deploy:** remove orphaned services when a revert releases a hold ([#363](https://github.com/polandy/skipper-cd/issues/363)) ([e8f681a](https://github.com/polandy/skipper-cd/commit/e8f681a0f23ba6016a95f0d030f5cdbdaf15cbc9))

## [0.29.0](https://github.com/polandy/skipper-cd/compare/v0.28.0...v0.29.0) (2026-10-27)


### ⚠ BREAKING CHANGES

* **nixos:** hosts with nixos_rebuild evaluate their system derivation once per new commit (about 10 s on x86, 24 s and 0.8 GB on a Raspberry Pi 4 class host) and rebuild once after the upgrade. Set `nixos_rebuild.change_detection: files` to keep the previous behavior.

### Features

* **nixos:** rebuild only when the host's system derivation changed ([#360](https://github.com/polandy/skipper-cd/issues/360)) ([80dbb4f](https://github.com/polandy/skipper-cd/commit/80dbb4fdaacadca9aecb3fcfecf680446f18cbda))

## [0.28.0](https://github.com/polandy/skipper-cd/compare/v0.27.0...v0.28.0) (2026-10-25)


### Features

* **nixos:** make the Docker dependency optional ([#358](https://github.com/polandy/skipper-cd/issues/358)) ([e7b327a](https://github.com/polandy/skipper-cd/commit/e7b327adf6c7434a8ec33e7364f566f907545aea))

## [0.27.0](https://github.com/polandy/skipper-cd/compare/v0.26.0...v0.27.0) (2026-10-20)


### Features

* **deploy:** back off, then hold, a change that fails before it starts ([#354](https://github.com/polandy/skipper-cd/issues/354)) ([d7766bd](https://github.com/polandy/skipper-cd/commit/d7766bdb0b51f09fb9d45c2886c9144a0308990f))
* **deploy:** hold a change whose new version failed until a push or retry ([#350](https://github.com/polandy/skipper-cd/issues/350)) ([ae6a18f](https://github.com/polandy/skipper-cd/commit/ae6a18fc00c1c5e69c3e24205f6e8570579f79d7))
* **deploy:** name the cause of a failed command in its event ([#353](https://github.com/polandy/skipper-cd/issues/353)) ([6fc79db](https://github.com/polandy/skipper-cd/commit/6fc79db6e26b921c9d185ca6d81d0b1ce42aa5c9))


### Bug Fixes

* **deploy:** roll each stack back to the commit it last ran ([#349](https://github.com/polandy/skipper-cd/issues/349)) ([31127c2](https://github.com/polandy/skipper-cd/commit/31127c25204f26c3ec90788b6bf9f4099b00d05e))
* **deploy:** stop warning about an empty stack set for reserved keys ([#356](https://github.com/polandy/skipper-cd/issues/356)) ([2c35a40](https://github.com/polandy/skipper-cd/commit/2c35a400369cf3fab9574f54d7116908f20a094a))
* **selfheal:** report healed only once the stack is healthy again ([#352](https://github.com/polandy/skipper-cd/issues/352)) ([6238c64](https://github.com/polandy/skipper-cd/commit/6238c64e7288729e4bcf3979ea3796b34042490a))

## [0.26.0](https://github.com/polandy/skipper-cd/compare/v0.25.2...v0.26.0) (2026-09-06)


### Features

* **deploy:** fast-forward the project_directory checkout before the stack phase ([#342](https://github.com/polandy/skipper-cd/issues/342)) ([41db0df](https://github.com/polandy/skipper-cd/commit/41db0df161fe957fb1f43ae289f6ffa802804445))
* **ui:** name which containers a deploy's change reached ([#340](https://github.com/polandy/skipper-cd/issues/340)) ([5c87bb1](https://github.com/polandy/skipper-cd/commit/5c87bb1a4e94da9868ff2870a806ae7a9224734e))


### Bug Fixes

* **deploy:** fail the nixos phase when its files cannot be hashed ([#321](https://github.com/polandy/skipper-cd/issues/321)) ([8416f02](https://github.com/polandy/skipper-cd/commit/8416f02636e21c6998519a2341d365e0c2bf2501))
* **preview:** move the stub's running images with the pushes that bump them ([#341](https://github.com/polandy/skipper-cd/issues/341)) ([84d4183](https://github.com/polandy/skipper-cd/commit/84d4183ffe06825155a460f9315e75a6ecedce13))
* **ui:** close header pop-outs through one surface registry ([3f14107](https://github.com/polandy/skipper-cd/commit/3f14107131e02382f39889f272c0733275d029e7))

## [0.25.2](https://github.com/polandy/skipper-cd/compare/v0.25.1...v0.25.2) (2026-08-30)


### Bug Fixes

* **deploy:** pin the build context on up, not just on build ([7034b2d](https://github.com/polandy/skipper-cd/commit/7034b2d8b37802c3053f2c02a9d56b2e9763795a))

## [0.25.1](https://github.com/polandy/skipper-cd/compare/v0.25.0...v0.25.1) (2026-08-28)


### Bug Fixes

* **deploy:** retry a failed git sync before giving up the run ([#314](https://github.com/polandy/skipper-cd/issues/314)) ([27a6dd6](https://github.com/polandy/skipper-cd/commit/27a6dd601528b577abeacf26c345bf1b9ee8e330))

## [0.25.0](https://github.com/polandy/skipper-cd/compare/v0.24.0...v0.25.0) (2026-08-28)


### Features

* **ui:** filter the Stacks view to the stacks with an available update ([#310](https://github.com/polandy/skipper-cd/issues/310)) ([453d3d0](https://github.com/polandy/skipper-cd/commit/453d3d0e98729aa12603c5ad1d1c9240451f9b64))


### Bug Fixes

* **ui:** hide the incident badge at zero instead of leaving an empty pill ([#312](https://github.com/polandy/skipper-cd/issues/312)) ([e937b85](https://github.com/polandy/skipper-cd/commit/e937b85740992e089b2be2287b7af849a4c5ac99))

## [0.24.0](https://github.com/polandy/skipper-cd/compare/v0.23.0...v0.24.0) (2026-08-27)


### Features

* **deploy:** report a standing config error once, not every run ([6f12bd2](https://github.com/polandy/skipper-cd/commit/6f12bd2b518b652e06c4ab0a3c4b88ba3c0dc2e0))
* **events:** collapse a repeated outcome into the record it repeats ([725deec](https://github.com/polandy/skipper-cd/commit/725deecdfe4acd5eba18c167332ea669210fd944))


### Bug Fixes

* **deploy:** build from the tree skipper hashed, not the project directory ([d77eb96](https://github.com/polandy/skipper-cd/commit/d77eb96964a868e4a84c757d4472cedfb6570425))

## [0.23.0](https://github.com/polandy/skipper-cd/compare/v0.22.1...v0.23.0) (2026-08-15)


### Features

* **deploy:** record a removed stack in the deploy history ([#303](https://github.com/polandy/skipper-cd/issues/303)) ([5e6fb30](https://github.com/polandy/skipper-cd/commit/5e6fb30bc30b9024e0a376397faae36985c0f70f))

## [0.22.1](https://github.com/polandy/skipper-cd/compare/v0.22.0...v0.22.1) (2026-08-10)


### Bug Fixes

* **ui:** line up the deploy and stack rows on a phone ([#301](https://github.com/polandy/skipper-cd/issues/301)) ([3a28645](https://github.com/polandy/skipper-cd/commit/3a286450875c6367ec0b8e20268196c3b40b8842))

## [0.22.0](https://github.com/polandy/skipper-cd/compare/v0.21.0...v0.22.0) (2026-08-09)


### Features

* **deploy:** mark a success as the retry of a rollback ([67e73b0](https://github.com/polandy/skipper-cd/commit/67e73b0e401d9af119bd5077901493da0d57f895))
* **logs:** a run that changes nothing logs one line ([5fd6761](https://github.com/polandy/skipper-cd/commit/5fd6761f4914e118f5d9dace0826a2dc82835f03))
* **logs:** exempt deploy-outcome lines from log ring eviction ([91df771](https://github.com/polandy/skipper-cd/commit/91df7710683bd37c67a1c836fe98540594591192))
* **logs:** print each changed file's diff on the console ([985c170](https://github.com/polandy/skipper-cd/commit/985c170a368a185ad97e2166c3ff71be0fd010ab))
* **notify:** report the versions a deploy actually put into service ([#272](https://github.com/polandy/skipper-cd/issues/272)) ([8cd360b](https://github.com/polandy/skipper-cd/commit/8cd360b68554877abf7c7d10b223bffb6f02bd91))
* read-only registry update check — "update available" in the Stacks view (ADR-0054) ([b2c8591](https://github.com/polandy/skipper-cd/commit/b2c8591a38d31191290424f9706199e2a2d55ef2))
* **roster:** carry outcome history and incidents on the stacks snapshot ([c29cedb](https://github.com/polandy/skipper-cd/commit/c29cedbe1951685fcb383ea7e8c7d9a0bc870082))
* **ui:** add the flake palette as a sixth built-in ui_theme ([a26b729](https://github.com/polandy/skipper-cd/commit/a26b72986c5dd8b7ff1b189eb45aef386098883f))
* **ui:** chronological log view with quick filters and the console's narrative ([32c5380](https://github.com/polandy/skipper-cd/commit/32c538097e978f0b701957a490b3bb1aee19c61a))
* **ui:** deploys status filter chips and header incident badge ([14182d9](https://github.com/polandy/skipper-cd/commit/14182d9a66b920971e9c9215eb0dc09e48b91a39))
* **ui:** fold repetition out of the per-stack deploy history ([c087ca0](https://github.com/polandy/skipper-cd/commit/c087ca0da36308e8e4e67b870a96c7b6a3b45a54))
* **ui:** fold routine health-timeline cycles and add a per-service phase strip ([caf5a9a](https://github.com/polandy/skipper-cd/commit/caf5a9aed19b7afc276b02d98492e18fd9b0b117))
* **ui:** incident badge toggles its Deploys filter off ([850ee47](https://github.com/polandy/skipper-cd/commit/850ee479fbc20c4f553718530286c639cac4cabf))
* **ui:** outcome strip, last-incident line and retry note ([cfa9edc](https://github.com/polandy/skipper-cd/commit/cfa9edc8cb3a303a364bbf665dca1f3bd05566ab))
* **ui:** severity thresholds and outcome-aware filtering in the log view ([bebf19c](https://github.com/polandy/skipper-cd/commit/bebf19ccf2006e6965a462ffa99bdba9a302e561))
* **update-check:** default update notifications off — the UI is the surface ([#285](https://github.com/polandy/skipper-cd/issues/285)) ([04e54ff](https://github.com/polandy/skipper-cd/commit/04e54ff989d1388e6d82019b6dcdcec7e2be52d7))


### Bug Fixes

* **deploy:** read running images the way docker actually reports them ([#275](https://github.com/polandy/skipper-cd/issues/275)) ([e6c2b70](https://github.com/polandy/skipper-cd/commit/e6c2b70b6dfc750f37484ea43393e2cfb34b7409))
* **deploy:** report a service as removed only when it left the compose file ([#276](https://github.com/polandy/skipper-cd/issues/276)) ([cef5a60](https://github.com/polandy/skipper-cd/commit/cef5a6043e5f62a1b23169ceba206da68ea34266))
* **health:** give the poller vars_file so compose stops warning ([f539108](https://github.com/polandy/skipper-cd/commit/f539108bbd52f6cc4f98ee616cbc66a301f95f1f))
* log discarded persistence errors and close review hygiene items ([#280](https://github.com/polandy/skipper-cd/issues/280)) ([9ae87cf](https://github.com/polandy/skipper-cd/commit/9ae87cf269f53e3952df9f93b6a7828cab059203))
* **logs:** don't pin the no-op run summary ([258b839](https://github.com/polandy/skipper-cd/commit/258b83942d6fbe697091b2802773fa4adee9bc93))
* **notify:** deliver heal_exhausted notifications ([dd5e9f1](https://github.com/polandy/skipper-cd/commit/dd5e9f1a8f7ab0f1e70ff2d24b53d610f7cd519f))
* **notify:** shorten image digests to docker's short form in version lines ([#277](https://github.com/polandy/skipper-cd/issues/277)) ([b4fd399](https://github.com/polandy/skipper-cd/commit/b4fd39909eb9f3e23b0357029f5e9c81e31c96c2))
* **peers:** poll the versioned /api/v1/audit with a 404-only legacy fallback ([#283](https://github.com/polandy/skipper-cd/issues/283)) ([eff2d05](https://github.com/polandy/skipper-cd/commit/eff2d0582575c68c0546ea407a99ca3f5319ef80))
* **test:** hold the wildcard address so the listen-failure test fails on macOS ([5ef0c9b](https://github.com/polandy/skipper-cd/commit/5ef0c9b06f4ca35a1df7dedf7d2d07ff006b6556))
* **ui:** keep a roster row's glyphs, version and name on one line ([#286](https://github.com/polandy/skipper-cd/issues/286)) ([1a98331](https://github.com/polandy/skipper-cd/commit/1a983312646bdb7860ef58d8d75024d775eb5114))
* **ui:** make the Logs view fit — and use — every display ([9559396](https://github.com/polandy/skipper-cd/commit/9559396acad7d0a0d15098f2dcf8df742abbafe0))
* **ui:** publish the roster as soon as discovery knows the stack set ([#273](https://github.com/polandy/skipper-cd/issues/273)) ([402d121](https://github.com/polandy/skipper-cd/commit/402d121a54b4311a6ebe96c9f9e5256f8c78d82b))
* **ui:** recover a page whose deploy stream went away ([#288](https://github.com/polandy/skipper-cd/issues/288)) ([2b88de4](https://github.com/polandy/skipper-cd/commit/2b88de453a5cc91912760122532ca444cfb94b16))
* **ui:** subscribe to deploy events before replaying history on SSE connect ([#279](https://github.com/polandy/skipper-cd/issues/279)) ([1232d6d](https://github.com/polandy/skipper-cd/commit/1232d6ddaae7d893e45a03b583ff2ebee65eb140))

## [0.21.0](https://github.com/polandy/skipper-cd/compare/v0.20.0...v0.21.0) (2026-07-30)


### Features

* **ui:** record that a toggle was attempted, and what a stray click hit ([#266](https://github.com/polandy/skipper-cd/issues/266)) ([90b2a39](https://github.com/polandy/skipper-cd/commit/90b2a3998d9244de8414f901f3ebe22abbaaef23))


### Bug Fixes

* **e2e:** close the two layout races that ate the UC11 toggle click ([#267](https://github.com/polandy/skipper-cd/issues/267)) ([ab5e36f](https://github.com/polandy/skipper-cd/commit/ab5e36feb96c9ab6a21bd993d96094a81c2f0898))
* **e2e:** retry the harness launch when a reserved port is stolen ([#268](https://github.com/polandy/skipper-cd/issues/268)) ([4ed82dd](https://github.com/polandy/skipper-cd/commit/4ed82dd6ef3a433180e331fa469e2b9c11f2da9c))
* report a listen failure instead of exiting from its goroutine ([#254](https://github.com/polandy/skipper-cd/issues/254)) ([8d9c035](https://github.com/polandy/skipper-cd/commit/8d9c0354400670c748a7205a9781d159cab3f381))
* **ui:** announce a refused autosync write instead of swallowing it ([#264](https://github.com/polandy/skipper-cd/issues/264)) ([4102191](https://github.com/polandy/skipper-cd/commit/410219165da813718ebee67a5f67242d9132db4a))
* **ui:** keep the web-font swap from shifting the layout ([#269](https://github.com/polandy/skipper-cd/issues/269)) ([e20b3fd](https://github.com/polandy/skipper-cd/commit/e20b3fd02924537f177f35b24b0c535c47c0a93b))
* **ui:** keep UI diagnostics where a failed test can reach them ([#265](https://github.com/polandy/skipper-cd/issues/265)) ([557e54f](https://github.com/polandy/skipper-cd/commit/557e54f919c0b7a6b669b197253720e2787a0feb))
* **ui:** publish the announce gate's state instead of sleeping past it ([#256](https://github.com/polandy/skipper-cd/issues/256)) ([ee6ebc5](https://github.com/polandy/skipper-cd/commit/ee6ebc5f6b21208baf77a8d34533c222990764c4))
* **ui:** stop the autosync drawer from swallowing switch clicks ([#231](https://github.com/polandy/skipper-cd/issues/231)) ([8db9a57](https://github.com/polandy/skipper-cd/commit/8db9a57d411ad9c4961982c493975e19a43ba7f5))

## [0.20.0](https://github.com/polandy/skipper-cd/compare/v0.19.0...v0.20.0) (2026-07-27)


### ⚠ BREAKING CHANGES

* **config:** a host config carrying a key skipper does not know — including one retired by an earlier rename (working_dir, health_check, health_poll_interval_seconds) — now fails to load instead of starting with the key silently ignored. Run `skipper -config <path> -validate` against each host config before rolling this version out. The NixOS module takes a configFile path and generates no YAML, so it is unaffected.
* **config:** stacks_base_dir is now relative to repo_dir. Replace an absolute value like /var/lib/skipper/repo/stacks with the relative "stacks", or omit it entirely for the repo root.

### Features

* **api:** add GET /api/v1/snapshot and dogfood it in the UI ([fd857f0](https://github.com/polandy/skipper-cd/commit/fd857f00e4c7dd3ccf3c1b853546475a9a1f7500))
* **config:** add per-stack and global rollback opt-out ([#205](https://github.com/polandy/skipper-cd/issues/205)) ([92b589f](https://github.com/polandy/skipper-cd/commit/92b589f62c1e0ab585d985badd2f59357a8c816a))
* **config:** interpret stacks_base_dir relative to repo_dir ([#180](https://github.com/polandy/skipper-cd/issues/180)) ([75a6676](https://github.com/polandy/skipper-cd/commit/75a6676459d3e602330f45be7f094f3e132813b1))
* **config:** make webhook_secret optional, reconcile is the baseline ([#204](https://github.com/polandy/skipper-cd/issues/204)) ([d72a731](https://github.com/polandy/skipper-cd/commit/d72a73117b489a92688d20cb7eff730d2e5ac3ea))
* **config:** reject unknown keys and add -validate to check a config ([136a9e7](https://github.com/polandy/skipper-cd/commit/136a9e7af70c90978c702db6b7dde34127caf480))
* **deploy:** a bootstrap run converges the host without refreshing images ([2cf1030](https://github.com/polandy/skipper-cd/commit/2cf1030baf6d65b767e55358893a5ccedf42f937))
* **notify:** name changed services with old→new image in deploy notifications ([#206](https://github.com/polandy/skipper-cd/issues/206)) ([e103fc8](https://github.com/polandy/skipper-cd/commit/e103fc82f77a89aa520dca4768be8b9a77b0c7ef))
* **ui-preview:** seed the failure states, and let skipper check the config ([29d40d3](https://github.com/polandy/skipper-cd/commit/29d40d3b7c85bc313810785eab30127ae02083d7))
* **ui:** accessibility sweep — contrast, focus, live regions, keyboard (T2.5–T2.10) ([#192](https://github.com/polandy/skipper-cd/issues/192)) ([63d508a](https://github.com/polandy/skipper-cd/commit/63d508ace568c141b8407fb3a3bc3795f8cc14aa))
* **ui:** add a Version column naming which service a deploy updated ([744ebc8](https://github.com/polandy/skipper-cd/commit/744ebc8a39a40382cea531c2d5e892ce460aa623))
* **ui:** always-visible search trigger — discoverable stack filter (T3.11) ([#193](https://github.com/polandy/skipper-cd/issues/193)) ([7532671](https://github.com/polandy/skipper-cd/commit/7532671eb4faf0c6c77ac220b8e7396a50bcab53))
* **ui:** answer "why did nothing happen" per stack in the Stacks roster ([8a5bce0](https://github.com/polandy/skipper-cd/commit/8a5bce08fbc38e2dd037712626c0057e982a3fb7))
* **ui:** collapse deploy-row secondary actions into ⋯ overflow menu (T3.13) ([#197](https://github.com/polandy/skipper-cd/issues/197)) ([9276096](https://github.com/polandy/skipper-cd/commit/9276096c8e9705cc89c75912e5e5416620cbb575))
* **ui:** filter container logs to one or more services ([#207](https://github.com/polandy/skipper-cd/issues/207)) ([538ea3f](https://github.com/polandy/skipper-cd/commit/538ea3f4120aa11a158667175bf66adbedb19ce6))
* **ui:** first-run header tour teaches the glyph-only controls (T3.15) ([1c69417](https://github.com/polandy/skipper-cd/commit/1c69417280c650fc7560d42b0c174dd31c03009a))
* **ui:** fold roster-row secondary actions into ⋯ overflow menu (T3.13b) ([#198](https://github.com/polandy/skipper-cd/issues/198)) ([20ac739](https://github.com/polandy/skipper-cd/commit/20ac73958b8139b2de0cb594ff0fdd50f64d55ea))
* **ui:** link every commit SHA to its commit on the forge ([#226](https://github.com/polandy/skipper-cd/issues/226)) ([65e69ee](https://github.com/polandy/skipper-cd/commit/65e69eedee988835e45f6a19ed026cf97eebdd14))
* **ui:** loading skeleton + retryable fetch-errors (T4.16/T4.17) ([#201](https://github.com/polandy/skipper-cd/issues/201)) ([7012acc](https://github.com/polandy/skipper-cd/commit/7012accee72a3f0029be8bcc37f901192f7481aa))
* **ui:** multi-host federated UI — fan peers' read data into one merged view (ADR-0048) ([0c8207f](https://github.com/polandy/skipper-cd/commit/0c8207f8364c42ad02fc53edac3fe9c9827ef765))
* **ui:** peer container logs — proxy a peer's container-logs SSE (ADR-0048) ([#189](https://github.com/polandy/skipper-cd/issues/189)) ([ae86615](https://github.com/polandy/skipper-cd/commit/ae86615cc36407550e3041e3506735538910703a))
* **ui:** peer health parity — inline health, containers & app-links for peers (ADR-0048) ([19e31d4](https://github.com/polandy/skipper-cd/commit/19e31d472ebfb1ec1bc0ef1948c8ac407ea3c7f8))
* **ui:** persist the Hosts filter per browser (ADR-0048 amendment) ([ce67f75](https://github.com/polandy/skipper-cd/commit/ce67f757e8bf12ca1884686046bba96ca92b3d6e))
* **ui:** show each service's running version in the Stacks view ([#216](https://github.com/polandy/skipper-cd/issues/216)) ([2ce78b6](https://github.com/polandy/skipper-cd/commit/2ce78b6f55817ce463c19c292135ab93966e80fa))
* **ui:** status-badge icons + solid worst-state chips (T3.14) ([#199](https://github.com/polandy/skipper-cd/issues/199)) ([f2e2e96](https://github.com/polandy/skipper-cd/commit/f2e2e968ebff5715ac7f7fca96b9d10e35c771de))
* **ui:** surface roster logs/hooks inline instead of behind the ⋯ menu ([f0133f1](https://github.com/polandy/skipper-cd/commit/f0133f19a84ecf74ea45580cad0927a2b869a1b1))
* **ui:** surface unhealthy stacks via a header beacon + attention band ([#190](https://github.com/polandy/skipper-cd/issues/190)) ([3ed2564](https://github.com/polandy/skipper-cd/commit/3ed2564f6a045217be546c73b17074d4d9321d71))
* **ui:** view-toggle active bar + options caret (T3.12) ([#196](https://github.com/polandy/skipper-cd/issues/196)) ([373c22c](https://github.com/polandy/skipper-cd/commit/373c22c1a4187e9a2b5d4d1fbe1f0607f33e3463))


### Bug Fixes

* **config:** redact repo_url credentials in the -validate report ([#222](https://github.com/polandy/skipper-cd/issues/222)) ([8a4ccbe](https://github.com/polandy/skipper-cd/commit/8a4ccbe1857aeef49d1678420d4baf116d7d0cbf))
* **notify:** skip image-change diff when compose file fails to parse ([#208](https://github.com/polandy/skipper-cd/issues/208)) ([8c0aeee](https://github.com/polandy/skipper-cd/commit/8c0aeee8388c4ab45f35a89c96c0900f6c392878))
* reject cross-site writes and cap concurrent container-log streams ([3864a91](https://github.com/polandy/skipper-cd/commit/3864a91c4e6eb081b4a75605ef8c16abb64a3807))
* **ui-preview:** use the current names for two retired config keys ([53b635b](https://github.com/polandy/skipper-cd/commit/53b635b3a88f2341b2aedaab6e1026a4cd29df0a))
* **ui:** carry the state baseline on the stream so a connecting client misses nothing ([255e147](https://github.com/polandy/skipper-cd/commit/255e1474204165e55490dcb3c3afa77952c1e47f))
* **ui:** keep an open roster panel across a stacks republish ([#227](https://github.com/polandy/skipper-cd/issues/227)) ([f749aa2](https://github.com/polandy/skipper-cd/commit/f749aa2be837266bfdafc5406402421f19e8f410))
* **ui:** let the pending tag give way before the stack name does ([2a48d1c](https://github.com/polandy/skipper-cd/commit/2a48d1ccc94c8efd8498a64755679cf63f9ddd13))
* **ui:** make drawer open-focus deterministic (de-flake UAA4) ([c843b8b](https://github.com/polandy/skipper-cd/commit/c843b8b458092876322721eb24a3b8c7e557eb5a))
* **ui:** make the peer-detail panel's accent line continuous with its row ([60c06ed](https://github.com/polandy/skipper-cd/commit/60c06ed0e93e3096d112c7813e3aacb2185e1bf0))
* **ui:** make the Version column readable on tablet and phone ([#225](https://github.com/polandy/skipper-cd/issues/225)) ([177b55e](https://github.com/polandy/skipper-cd/commit/177b55e39f9c6eec77d9c171a0e1b1db3da64e34))
* **ui:** move the deploy-row health pill into the status column ([0bdf66b](https://github.com/polandy/skipper-cd/commit/0bdf66bdd571fb26a4d2846936bfd09738c06904))
* **ui:** order autosync snapshots by version so a switch never snaps back ([020093b](https://github.com/polandy/skipper-cd/commit/020093b5a193192a95a2a27694068035c5314899))
* **ui:** repair four Tier-1 UI defects ([#191](https://github.com/polandy/skipper-cd/issues/191)) ([01ff63a](https://github.com/polandy/skipper-cd/commit/01ff63ad58db80087acf4d4ff4b7c3f45705fc27))

## [0.19.0](https://github.com/polandy/skipper-cd/compare/v0.18.0...v0.19.0) (2026-07-21)


### ⚠ BREAKING CHANGES

* **config:** rename health_check to deploy_health_check, health_poll_interval_seconds to runtime_health_poll_interval_seconds
* **config:** working_dir must become project_directory in any existing skipper.yaml before upgrading — the YAML decoder is not strict, so a stale key is silently ignored rather than erroring.

### Features

* **config:** absolute-path checks, dead self_heal override warning, hook-timeout warning ([0a38a37](https://github.com/polandy/skipper-cd/commit/0a38a378114428b24a83366689ca7435e1ee4a5f))
* **config:** default stack_discovery to true (ADR-0043) ([0439e66](https://github.com/polandy/skipper-cd/commit/0439e66b8725e3d3a9c23f6daa87cd57a7caef28))
* **config:** fold per-stack overrides into the host config (ADR-0043) ([c7ca5ee](https://github.com/polandy/skipper-cd/commit/c7ca5eed4f3e61af8ed5fcd2bd87871efd320d71))
* **config:** require webhook_secret ([7ee4134](https://github.com/polandy/skipper-cd/commit/7ee41349f7971f850b1f4ddc582d8f761da31102))
* **config:** shift compose validation to discovery + extract internal/compose ([eb992e6](https://github.com/polandy/skipper-cd/commit/eb992e6d33fb6c5333b4660e9aa0022a20b5fa1e))
* **config:** validate rollout service names against compose at discovery ([5a57ec6](https://github.com/polandy/skipper-cd/commit/5a57ec6e03dd125821170037e2820921de60ee86))
* **config:** validate vars_file and working_dir, add startup warnings ([246b706](https://github.com/polandy/skipper-cd/commit/246b706239dceabc96413abaf30131219008cb83))
* **deploy:** auto-gate deploys on the compose file's own healthcheck ([9bc6f6e](https://github.com/polandy/skipper-cd/commit/9bc6f6ee2a155b55e6562d694f1ff7876a52400f))
* **deploy:** explicit + on-demand opt-out for the auto health gate (ADR-0049) ([9516247](https://github.com/polandy/skipper-cd/commit/951624727044bf7b80c44df48fc86746a357c3bf))
* **deploy:** warn when on_demand_containers doesn't match a container_name ([2407363](https://github.com/polandy/skipper-cd/commit/2407363270534de5cfa64bbba1ea311bd215721f))
* **deploy:** zero-downtime rollout for Traefik-fronted services ([#146](https://github.com/polandy/skipper-cd/issues/146)) ([7e41d4d](https://github.com/polandy/skipper-cd/commit/7e41d4df060228d32916ade997bede27e0d39947))
* **logging:** add pretty console output, make it the default log_format ([6df79a2](https://github.com/polandy/skipper-cd/commit/6df79a296a286c6ff761d5d44971c7ebee7479a2))
* **ui:** generalize tap-tip bubble to every glyph-only control ([0024ab7](https://github.com/polandy/skipper-cd/commit/0024ab7243ee98c13b3e4d8f8632bf9b9003ffce))
* **ui:** restyle the Logs view as a page-sized clog-panel ([7d01fe4](https://github.com/polandy/skipper-cd/commit/7d01fe43d930a248fc2ba35ac0a7e7ddefc95f73))
* **ui:** serve the app shell gzip-compressed when the client supports it ([d9a2aba](https://github.com/polandy/skipper-cd/commit/d9a2aba68dcaac3c8bdc52066a37a4a66395083b))


### Bug Fixes

* **selfheal:** never heal an idle on-demand container ([#172](https://github.com/polandy/skipper-cd/issues/172)) ([07a7115](https://github.com/polandy/skipper-cd/commit/07a71157c526eac133f153335da5b5acf5726456))


### Code Refactoring

* **config:** rename health_check to deploy_health_check, health_poll_interval_seconds to runtime_health_poll_interval_seconds ([cb8fd13](https://github.com/polandy/skipper-cd/commit/cb8fd13cc0b1a0f89d5d9502b469948b2411f545))
* **config:** rename working_dir to project_directory, add project_directory_base ([f09689e](https://github.com/polandy/skipper-cd/commit/f09689ee6b480734e5eac0ded897959d24e0e5f9))

## [0.18.0](https://github.com/polandy/skipper-cd/compare/v0.17.0...v0.18.0) (2026-07-19)


### Features

* **deploy:** pre-/post-deploy hooks for backup-before-update ([#139](https://github.com/polandy/skipper-cd/issues/139)) ([c3e65d7](https://github.com/polandy/skipper-cd/commit/c3e65d7f8e07ae176fd679cf30b7f4a27aa30f5b))
* **hooks:** surface deploy hooks in the web UI ([#145](https://github.com/polandy/skipper-cd/issues/145)) ([c860ff2](https://github.com/polandy/skipper-cd/commit/c860ff28c04e0f0e204b6fd210e8336c2695755f))
* **ui:** app-link icon for Traefik-routed stacks (ADR-0041) ([6f07c01](https://github.com/polandy/skipper-cd/commit/6f07c01060f86adf03668725641f09fe9be966cc))

## [0.17.0](https://github.com/polandy/skipper-cd/compare/v0.16.0...v0.17.0) (2026-07-19)


### Features

* live container logs in the UI (ADR-0037) ([eebdc45](https://github.com/polandy/skipper-cd/commit/eebdc458e1f205c5759698f14babc8f4790aadd2))
* **orphans:** detect orphaned & unmanaged compose projects (ADR-0036) ([e9661bd](https://github.com/polandy/skipper-cd/commit/e9661bd18503854d9a2fe906b8d0db45bb7a0f46))
* **ui:** add Stacks roster view ([b748f27](https://github.com/polandy/skipper-cd/commit/b748f2778901e664ec8acd15eb86707412d3b80e))
* **ui:** jump between Deploys and Stacks views per stack ([c98a5b7](https://github.com/polandy/skipper-cd/commit/c98a5b7eeb846e77c256f5fa277836edee9bad15))


### Bug Fixes

* **config:** validate ports and command timeout at load ([#136](https://github.com/polandy/skipper-cd/issues/136)) ([72eac3d](https://github.com/polandy/skipper-cd/commit/72eac3dbd60414075e8c0534b86f94f77b138a0c))
* **docker:** run the container as non-root, harden the compose example ([56b843c](https://github.com/polandy/skipper-cd/commit/56b843ce585947281149c68ecd10a6c12efd1d1b))
* recover panics in background goroutines, thread ctx into live notify delivery ([728c4b6](https://github.com/polandy/skipper-cd/commit/728c4b6119ffbff322cbd953c82e9e6e35426851))
* security/deps audit round 2 (path traversal, error-wrap, file perms, Go 1.26.5) ([d836ae0](https://github.com/polandy/skipper-cd/commit/d836ae0443fd29255697aebb60f4845f6239e2f9))

## [0.16.0](https://github.com/polandy/skipper-cd/compare/v0.15.0...v0.16.0) (2026-07-18)


### Features

* **dev:** add ui-preview for eyeballing the web UI ([#120](https://github.com/polandy/skipper-cd/issues/120)) ([d77a8ad](https://github.com/polandy/skipper-cd/commit/d77a8ad4066db69672ae8ed51ced33f3cbdce596))


### Bug Fixes

* **ui:** reconnect the /api/logs stream after a fatal error ([#117](https://github.com/polandy/skipper-cd/issues/117)) ([943fdd1](https://github.com/polandy/skipper-cd/commit/943fdd19c1ccc9ff8e7a68803820115302031dd5))
* **ui:** recover connection indicator from a fatal SSE stream error ([#116](https://github.com/polandy/skipper-cd/issues/116)) ([8440e42](https://github.com/polandy/skipper-cd/commit/8440e42ea57b8a9dcee412ccfe686ef2166438f0))
* **ui:** scope IconsHandler to static/icons and fail-fast on missing sw.js ([#114](https://github.com/polandy/skipper-cd/issues/114)) ([06fe8a3](https://github.com/polandy/skipper-cd/commit/06fe8a34a5e18ec1cbaf08ce5eff0b0545ac7b1a))

## [0.15.0](https://github.com/polandy/skipper-cd/compare/v0.14.0...v0.15.0) (2026-07-18)


### Features

* **config:** anchor discovery skipper.yaml at stacks_base_dir ([#113](https://github.com/polandy/skipper-cd/issues/113)) ([b5c9dff](https://github.com/polandy/skipper-cd/commit/b5c9dff30b0634b9ea7674ddc739a30a905b51bc))
* **config:** show the offending skipper.yaml excerpt in discovery errors ([2c677ee](https://github.com/polandy/skipper-cd/commit/2c677ee9f971d2841f41bb90e81bb853a49afe6c))
* stack discovery from the deploy repo (ADR-0034) ([#109](https://github.com/polandy/skipper-cd/issues/109)) ([858d57e](https://github.com/polandy/skipper-cd/commit/858d57e986a9e5c167d1c8dfe63c0d9a6da5e803))
* **ui:** stack-discovery UI surface with skipper.yaml error excerpts ([#111](https://github.com/polandy/skipper-cd/issues/111)) ([2c677ee](https://github.com/polandy/skipper-cd/commit/2c677ee9f971d2841f41bb90e81bb853a49afe6c))


### Bug Fixes

* **ui:** panel lifecycle, pending-tag escaping + refresh, keyboard health pill ([#112](https://github.com/polandy/skipper-cd/issues/112)) ([617d87c](https://github.com/polandy/skipper-cd/commit/617d87c32ff4c076f675c64a499c9a02bf2846c8))

## [0.14.0](https://github.com/polandy/skipper-cd/compare/v0.13.0...v0.14.0) (2026-07-18)


### Features

* **audit:** durable per-stack deploy history (ADR-0033) ([#102](https://github.com/polandy/skipper-cd/issues/102)) ([406d299](https://github.com/polandy/skipper-cd/commit/406d299216a249a52ed96aa6f4a302a826589ada))
* **config:** enable the web UI by default ([5ff2ba3](https://github.com/polandy/skipper-cd/commit/5ff2ba318a131c8c73bf0ee701880a54ad1f7f28))
* **ui:** self-heal row detail badge and drifted-services panel ([#105](https://github.com/polandy/skipper-cd/issues/105)) ([9edc848](https://github.com/polandy/skipper-cd/commit/9edc8481990ccf27b412766c4c0f2e962c344e28))

## [0.13.0](https://github.com/polandy/skipper-cd/compare/v0.12.0...v0.13.0) (2026-07-17)


### Features

* **deploy:** stack deploy ordering via depends_on ([#101](https://github.com/polandy/skipper-cd/issues/101)) ([8f8e6fa](https://github.com/polandy/skipper-cd/commit/8f8e6fa4b3a6b7edf36b35a6e0ff094996f61c24))
* **healthwatch:** alert on own-stack health transitions (ADR-0031) ([bbd94c2](https://github.com/polandy/skipper-cd/commit/bbd94c2ae7c4cb106445ab4a5117be9068b7ee30))
* **healthwatch:** per-service alert cooldown with catch-up ([#100](https://github.com/polandy/skipper-cd/issues/100)) ([1cd70eb](https://github.com/polandy/skipper-cd/commit/1cd70eb376b470260b8c5f8b79eb925bef3f7d84))
* **selfheal:** add opt-in runtime-drift self-heal (ADR-0029) ([#94](https://github.com/polandy/skipper-cd/issues/94)) ([06e8731](https://github.com/polandy/skipper-cd/commit/06e8731e7fd1a0278acf000ee0e720bd0e4f2e31))
* **ui:** health-watch status history in the per-service panel (ADR-0031) ([e141474](https://github.com/polandy/skipper-cd/commit/e141474d77eb5c6efad891b20493324a955ba7e7))


### Bug Fixes

* **ui:** bind deploy error box to its row + carry diffs on rolled-back events ([#95](https://github.com/polandy/skipper-cd/issues/95)) ([368535e](https://github.com/polandy/skipper-cd/commit/368535e6eaf492f02b34c6e994badb6c6b31c520))
* **ui:** enforce one open panel per deploy row ([#98](https://github.com/polandy/skipper-cd/issues/98)) ([4597fe3](https://github.com/polandy/skipper-cd/commit/4597fe3619687d3a56cdd76ab2bf3f590c3dd83a))

## [0.12.0](https://github.com/polandy/skipper-cd/compare/v0.11.0...v0.12.0) (2026-07-16)


### Features

* **deploy:** health-check-gated rollback ([#71](https://github.com/polandy/skipper-cd/issues/71)) ([1eb5bcf](https://github.com/polandy/skipper-cd/commit/1eb5bcf68d67e3eec621d256dac46e5fe47ac2ff))
* **notify:** optional per-target message prefix for signal ([#78](https://github.com/polandy/skipper-cd/issues/78)) ([a480e5d](https://github.com/polandy/skipper-cd/commit/a480e5d8657ebb9853fd3787eb5131f09fc28075))
* **ui:** glyph-only header with a view-options popover ([6d5ee2f](https://github.com/polandy/skipper-cd/commit/6d5ee2fee9023e508ff1ec6ab3ed6501ba43e76a))
* **ui:** live stack health — poller + ADR-0027 ([#83](https://github.com/polandy/skipper-cd/issues/83)) ([65dc66d](https://github.com/polandy/skipper-cd/commit/65dc66d033673ee6cb13c2ea9b66e54bc4a12f65))
* **ui:** prompt to reload when a new PWA version is waiting ([#74](https://github.com/polandy/skipper-cd/issues/74)) ([489d291](https://github.com/polandy/skipper-cd/commit/489d291196cea5a40af6115aa337e08dfc5b9d54))
* **ui:** render live stack-health pill in the deploy view ([#84](https://github.com/polandy/skipper-cd/issues/84)) ([3bd28af](https://github.com/polandy/skipper-cd/commit/3bd28af837915cca8ee6891c2bcf960bc2633d34))
* **ui:** show commit metadata in the diff panel ([c706a84](https://github.com/polandy/skipper-cd/commit/c706a84ffc8935d631c2456c1a315aeeb2647c5a))
* **ui:** show repo-relative file paths in deploy events ([c41d32d](https://github.com/polandy/skipper-cd/commit/c41d32d6b464d73dca56e8e7a0a25771ddd8e8e7))
* **ui:** type-to-search filter for the deploys view ([#77](https://github.com/polandy/skipper-cd/issues/77)) ([2a74f45](https://github.com/polandy/skipper-cd/commit/2a74f45701af2f545f70349a7fa7b4971e53f1a9))
* **ui:** upcoming-deploys look-ahead in the header ([#76](https://github.com/polandy/skipper-cd/issues/76)) ([eaf7c77](https://github.com/polandy/skipper-cd/commit/eaf7c7761965e58cb947156cb04e203d7679534b))


### Bug Fixes

* **deploy:** carry diffs on a reconciled _nixos success ([28d1c54](https://github.com/polandy/skipper-cd/commit/28d1c54d6dfee74088bdf55fd704988e148b0f27))
* **deploy:** keep the diff base while a change is queued ([d8763a8](https://github.com/polandy/skipper-cd/commit/d8763a80c76f9352c1487240253f27655b28c00f))
* **deploy:** reconcile a self-restart-interrupted nixos-rebuild into success ([#79](https://github.com/polandy/skipper-cd/issues/79)) ([d1d6c29](https://github.com/polandy/skipper-cd/commit/d1d6c296e343ecfd69e306dcb57adde64c4b483d))

## [0.11.0](https://github.com/polandy/skipper-cd/compare/v0.10.0...v0.11.0) (2026-07-14)


### Features

* **ui:** configurable UI themes with an opt-in per-browser switcher ([59d01ce](https://github.com/polandy/skipper-cd/commit/59d01ce5c953dfad51c295f65b321fb98f373041))

## [0.10.0](https://github.com/polandy/skipper-cd/compare/v0.9.0...v0.10.0) (2026-07-14)


### Features

* **notify:** outbound deploy notifications ([3e3bbc9](https://github.com/polandy/skipper-cd/commit/3e3bbc91f76dfae4f7473ed70e2d34cb3972e72c))

## [0.9.0](https://github.com/polandy/skipper-cd/compare/v0.8.1...v0.9.0) (2026-07-13)


### Features

* **ui:** installable PWA with app-shell caching ([90ba588](https://github.com/polandy/skipper-cd/commit/90ba588f2103c4b03228cd77a8499002d1a88e37))
* **ui:** show branch and commit in the header build identity ([1c7a384](https://github.com/polandy/skipper-cd/commit/1c7a384ca569240c74ed3b5ee96b9597091e08c1))
* **ui:** version tooltip and portrait header display ([310c9c3](https://github.com/polandy/skipper-cd/commit/310c9c3e447ee20d0224979103b57e26ed48958a))


### Bug Fixes

* **autosync:** collapse UI overrides to inherit at the baseline ([ca7184c](https://github.com/polandy/skipper-cd/commit/ca7184c8e0be7cfd3a36f3846d8f6735943a6e0e))
* **ui:** compact mobile header without horizontal overflow ([bd5e783](https://github.com/polandy/skipper-cd/commit/bd5e7836db2ead0199cb6881b0aa9ceda0da993b))
* **ui:** optically center the header ship logo ([7f2e494](https://github.com/polandy/skipper-cd/commit/7f2e49486d2a0c15c9f85762bc3e6c14b940b353))
* **ui:** replace queued row on resume and carry its diff ([3b670c9](https://github.com/polandy/skipper-cd/commit/3b670c9c5f2c01c8c397b3e8e1edc82fdfd60fd2))

## [0.8.1](https://github.com/polandy/skipper-cd/compare/v0.8.0...v0.8.1) (2026-07-12)


### Bug Fixes

* **nixos:** keep --same-dir so the rebuild finds the flake ([999be1f](https://github.com/polandy/skipper-cd/commit/999be1fb5c9088087f571a7d8b6c18958deeb554))
* **nixos:** run self-update rebuild fire-and-forget to end the shutdown wedge ([0bb4e10](https://github.com/polandy/skipper-cd/commit/0bb4e10aa96b90f9a37b9e6acd82ab4d0f8ac66b))

## [0.8.0](https://github.com/polandy/skipper-cd/compare/v0.7.0...v0.8.0) (2026-07-12)


### Features

* **ui:** always hide skipped deploys, remove skip-filter toggle ([2d91ad2](https://github.com/polandy/skipper-cd/commit/2d91ad26b6a9b9d737d27af6042dd6aa2eb33f5e))
* **ui:** show deployed version in header ([9f00c99](https://github.com/polandy/skipper-cd/commit/9f00c99a2a04229c903b3fdd6d93c2aad072b38c))

## [0.7.0](https://github.com/polandy/skipper-cd/compare/v0.6.0...v0.7.0) (2026-07-11)


### Features

* **nixos:** self-heal skipper-cd after a failed self-update ([0a5514d](https://github.com/polandy/skipper-cd/commit/0a5514d3b57a29c839d5bcc822503f9c29c55af9))


### Bug Fixes

* **command:** bound cmd.Wait with WaitDelay to unwedge self-update shutdown ([fe07e8b](https://github.com/polandy/skipper-cd/commit/fe07e8b32056cb484ea9e49f38f99ace471003b8))

## [0.6.0](https://github.com/polandy/skipper-cd/compare/v0.5.0...v0.6.0) (2026-07-11)


### Features

* **ui:** give _nixos a recognizable icon and content diffs ([2d8d3eb](https://github.com/polandy/skipper-cd/commit/2d8d3eba1b3613c7aac5b555d3d6d96bd8306402))
* **ui:** give _nixos a recognizable icon and content diffs ([94ef58d](https://github.com/polandy/skipper-cd/commit/94ef58d79c3ac846141ca66fc20568dd8caf3158))
* **ui:** self-host fonts and add data-testid test hooks ([62519d0](https://github.com/polandy/skipper-cd/commit/62519d0651adc2efe78a1f6ce0bc5f65a3a41288))

## [0.5.0](https://github.com/polandy/skipper-cd/compare/v0.4.0...v0.5.0) (2026-07-11)


### Features

* **autosync:** add autosync/queue HTTP API and live SSE ([fd0e2ec](https://github.com/polandy/skipper-cd/commit/fd0e2ec75d6a21ab7cf88a9dc7097ee6ef3aec9c))
* **autosync:** add config toggles and resolution controller + queue ([5514f2d](https://github.com/polandy/skipper-cd/commit/5514f2d38f0a8490fd0396337a45dee52521165c))
* **autosync:** defer and queue deploys while autosync is paused ([552a4c4](https://github.com/polandy/skipper-cd/commit/552a4c42ed30bddb82545c472ddb4575c2e99137))
* **autosync:** pause deploys globally or per stack with a queued-changes queue ([cb3db12](https://github.com/polandy/skipper-cd/commit/cb3db1261b415937c5e7aec9a36ccad6a453c113))
* **brand:** update README logo to the container-ship design ([34ab06f](https://github.com/polandy/skipper-cd/commit/34ab06f03c5cc1c1df630889d6ac8250acf4e8ab))
* **icons:** add stack icon resolution and caching package ([68fbb4f](https://github.com/polandy/skipper-cd/commit/68fbb4fe0a7f3ef0a6651fc7e8ed7c73ef24b6ac))
* **icons:** fall back to PNG then WebP when no SVG exists ([b655479](https://github.com/polandy/skipper-cd/commit/b65547990ae7d9be4065507a4260f966d4141f44))
* per-stack service icons and ArgoCD-style autosync ([ffc3366](https://github.com/polandy/skipper-cd/commit/ffc3366ca5288d0c68a3c1fdef2cc3b0fd53556b))
* **ui:** autosync controls, pending count, and queue drawer ([09bda61](https://github.com/polandy/skipper-cd/commit/09bda618015eb538198bd5fc7b403434d892063e))
* **ui:** newest-first, sortable, paginated log view ([#14](https://github.com/polandy/skipper-cd/issues/14)) ([072f356](https://github.com/polandy/skipper-cd/commit/072f35675c78f86b716a405a1a8da3f109d495c2))
* **ui:** show per-stack service icons in the deploy table ([dffaafc](https://github.com/polandy/skipper-cd/commit/dffaafc9ebb176f4159688b574ecb4c1426c514a))


### Bug Fixes

* **autosync:** drop a stack from the queue once it is no longer paused ([3a4bd67](https://github.com/polandy/skipper-cd/commit/3a4bd67c500d533e1b4633954ffb58f896173371))
* **brand:** rename logo asset to refresh GitHub's image cache ([1720247](https://github.com/polandy/skipper-cd/commit/17202476c40e9857a646de8e4b340674448609eb))
* **deploy:** revert nix hashes when a rebuild fails but skipper survives ([#15](https://github.com/polandy/skipper-cd/issues/15)) ([6c5d223](https://github.com/polandy/skipper-cd/commit/6c5d2234286f43b7a8530895416c1ac21fc63d63))

## [0.4.0](https://github.com/polandy/skipper-cd/compare/v0.3.1...v0.4.0) (2026-07-10)


### Features

* **ui:** diff pill on deploy-complete lines in the log view ([0e052e3](https://github.com/polandy/skipper-cd/commit/0e052e358bc2b26fc650c6456f27992b487107bf))
* **ui:** make deploy lifecycle scannable in the log view ([fa0c7b8](https://github.com/polandy/skipper-cd/commit/fa0c7b83ebdd6f886f0d09f863803b6e4aa57007))
* **ui:** replace PNG logo with theme-aware helm SVG ([e0e0eb0](https://github.com/polandy/skipper-cd/commit/e0e0eb05d570b522aacb3df5141f0446034f136a))
* **ui:** swap helm logo for container-ship variant ([859e7e7](https://github.com/polandy/skipper-cd/commit/859e7e7addd95a9531ee5c095b1cbdba4ea63fac))
* **ui:** switch to Catppuccin theme with Mocha default and Latte toggle ([e509065](https://github.com/polandy/skipper-cd/commit/e5090655dd1b3f0a56363d7b1409d06c7b1951f5))


### Bug Fixes

* **git:** pin origin to the configured repo_url on sync ([45ca228](https://github.com/polandy/skipper-cd/commit/45ca228cedf491da44195090502c899f23e28d6a))
* **git:** pin origin to the configured repo_url on sync ([fb0919e](https://github.com/polandy/skipper-cd/commit/fb0919e83d249dc84a28400ecd7868b693694223))
* **git:** redact credentials in the clone log ([ed4d9fc](https://github.com/polandy/skipper-cd/commit/ed4d9fcb281cc900c2d7919add0118ee67bb9bfd))
* **git:** redact credentials in the clone log ([6d5c5e7](https://github.com/polandy/skipper-cd/commit/6d5c5e7f4da226e88451d9b2de7e2ea3155f35e5))
* **nixos:** run rebuild in a transient unit to survive self-restart ([cfc99c3](https://github.com/polandy/skipper-cd/commit/cfc99c330745430302b346d5a797f2b3aad3338e))

## [0.3.1](https://github.com/polandy/skipper-cd/compare/v0.3.0...v0.3.1) (2026-07-10)


### Bug Fixes

* **module:** ignore missing /run/secrets in service sandbox ([c1b9bed](https://github.com/polandy/skipper-cd/commit/c1b9bed1107af10018c7c8f539166d7cad65435b))

## [0.3.0](https://github.com/polandy/skipper-cd/compare/v0.2.0...v0.3.0) (2026-07-09)


### Features

* automatic rollback on failed docker compose up ([9dce6e1](https://github.com/polandy/skipper-cd/commit/9dce6e18101620fac87e75aac859af9eb635de06))
* **config:** add log_format option for JSON logs ([d846e9c](https://github.com/polandy/skipper-cd/commit/d846e9cc1109f851938b1c619e674e190d86af82))
* **docker:** add container HEALTHCHECK against /healthz ([9a6f4b9](https://github.com/polandy/skipper-cd/commit/9a6f4b91a1d803aad448fe99e853731b0bf713b3))
* graceful shutdown and read-header timeouts for HTTP servers ([060f8ff](https://github.com/polandy/skipper-cd/commit/060f8ff278dc47f6a67a842c6db5bbda8d87978f))
* **metrics:** count deploy runs waiting on the deploy lock ([2c565e7](https://github.com/polandy/skipper-cd/commit/2c565e7eb01d35cf38f3a2ba726495ec06e24d23))
* report repository sync health via /healthz ([b2f6b79](https://github.com/polandy/skipper-cd/commit/b2f6b7978ca6fabe400cd9f58ae6806c7168d33e))
* **webhook:** only deploy pushes to the configured branch ([5516565](https://github.com/polandy/skipper-cd/commit/55165655697bc34ce05f6cdac6fff8ef002e2c95))


### Bug Fixes

* **config:** reject empty, duplicate and reserved stack names ([d207e19](https://github.com/polandy/skipper-cd/commit/d207e1965f48fcdf8879c4a8cf0e1f404485a267))
* enforce command_timeout_seconds per command instead of per run ([08724b1](https://github.com/polandy/skipper-cd/commit/08724b189cc9b674335c66928c01b1e29bcb98eb))
* exclude locally-built images from docker compose pull ([937e7a5](https://github.com/polandy/skipper-cd/commit/937e7a51cca80fc302b3d435b64c2a6570a5d221))
* gitignore actual binary name skipper instead of skipper-cd ([f715469](https://github.com/polandy/skipper-cd/commit/f7154696c0371e21d74f7e089d7f651e758f320e))
* **git:** re-clone when repo dir exists but is not a git clone ([78b4dde](https://github.com/polandy/skipper-cd/commit/78b4ddef5c5a13058d7dac152b57cb40b955397b))
* **module:** set TimeoutStopSec and pull in network-online.target ([d692285](https://github.com/polandy/skipper-cd/commit/d69228504ee59fc80a294864635c5685174a7d43))
* **ui:** close SSE stream when keepalive write fails ([420a144](https://github.com/polandy/skipper-cd/commit/420a144d420d436c4cf5b9abc820763f86a60a57))
* **ui:** update rolled-back rows in place and fix files pill attribute ([67126f4](https://github.com/polandy/skipper-cd/commit/67126f4a433050b4f361dc035866c074c214749f))
* use original compose dir as project-directory during rollback ([c0810e8](https://github.com/polandy/skipper-cd/commit/c0810e8912779285061385ec196cad5a8a9257ab))
* **webhook:** limit request body size to 1 MiB ([db129e3](https://github.com/polandy/skipper-cd/commit/db129e3a6c7fb031c8811f9cba0dcb42b450151a))
* write state and history files atomically ([2ca481f](https://github.com/polandy/skipper-cd/commit/2ca481fd6e78e0b8b43a1d14f278cda6e81c7976))
