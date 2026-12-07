# AI usage in this project

## 1. Media

The icons, splash screen image an the about screen image have been generated using Googles Gemini.

## 2. Specifications

This project has been coded using agentic workflows. The contents of SPECS.md and additional documents under the docs/ folder
contain rules, feature definitions and architectural design information.
The AGENTS.md contains rules defining the behavior and allowances for the AI agent.

## 3. Code

The workflow this project is using looks like this:

1. Features are designed and specified using Claude code (Web-UI). They are refined es long as they don't fully meet the authors expectations
2. The fully specified features then are written to the previously mentioned design documents
3. Coding then is mainly done using the Claude agent, using a new branch named after the milestone or feature
4. A code review is done by the author and changes are applied or the agent is instructed to apply them, depending on the issue found
5. Changes are Merged to the main branch

## 4. Repository

The main repository resides on my private Home-Server using [Gitea](https://about.gitea.com/). If a feature is ready and tested, it is pushed to this Github repository.
For anybody interested: My Home Server is a StarFive VisionFive 2 (RISC-V 64). The Gitea actions are then executed using this base image: [Archlinux RISC-V base image](https://github.com/Nightwulf/riscv-archlinux-image)

## 5. Disclaimer

I know, that AI usage is under heavy discussion and not everybody likes it or wants to use products made with AI.
This is why I openly declare the usage and how and with which AI agents the work is done. 

*Please grant me one whish: as I said, it is absolutely ok for me that people don't like or use such products. Please be so kind to let me use it without hate comments or other disrespectful behavior. Thank you!*