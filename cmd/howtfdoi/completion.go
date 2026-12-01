package main

import (
	"fmt"
	"os"
	"strings"
)

// completionBash returns a bash completion script for howtfdoi.
func completionBash() string {
	return `# bash completion for howtfdoi
_howtfdoi() {
    local cur prev
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"

    local flags="-c -e -x -v --version --help"

    if [[ "${prev}" == "completion" ]]; then
        COMPREPLY=($(compgen -W "bash zsh fish" -- "${cur}"))
        return 0
    fi
    if [[ "${prev}" == "config" ]]; then
        COMPREPLY=($(compgen -W "init update example path" -- "${cur}"))
        return 0
    fi

    case "${cur}" in
        -*)
            COMPREPLY=($(compgen -W "${flags}" -- "${cur}"))
            return 0
            ;;
    esac

    if [[ ${COMP_CWORD} -eq 1 ]]; then
        COMPREPLY=($(compgen -W "completion config" -- "${cur}"))
        return 0
    fi

    COMPREPLY=()
}

complete -F _howtfdoi howtfdoi
`
}

// completionZsh returns a zsh completion script for howtfdoi.
func completionZsh() string {
	return `#compdef howtfdoi

_howtfdoi() {
    if [[ ${words[2]} == completion ]]; then
        _values 'shell' bash zsh fish
        return
    fi
    if [[ ${words[2]} == config ]]; then
        _values 'config command' init update example path
        return
    fi
    _arguments \
        '-c[Copy command to clipboard]' \
        '-e[Show multiple examples]' \
        '-x[Execute the command after confirmation]' \
        '-v[Enable verbose logging]' \
        '--version[Show version information]' \
        '--help[Show help]' \
        '*:query: '
}

_howtfdoi "$@"
`
}

// completionFish returns a fish completion script for howtfdoi.
func completionFish() string {
	return `# fish completion for howtfdoi
complete -c howtfdoi -f
complete -c howtfdoi -s c -d 'Copy command to clipboard'
complete -c howtfdoi -s e -d 'Show multiple examples'
complete -c howtfdoi -s x -d 'Execute the command after confirmation'
complete -c howtfdoi -s v -d 'Enable verbose logging'
complete -c howtfdoi -l version -d 'Show version information'
complete -c howtfdoi -l help -d 'Show help'
complete -c howtfdoi -n '__fish_use_subcommand' -a completion -d 'Print a shell completion script'
complete -c howtfdoi -n '__fish_seen_subcommand_from completion' -a 'bash zsh fish'
complete -c howtfdoi -n '__fish_use_subcommand' -a config -d 'Create, update, or print the config file'
complete -c howtfdoi -n '__fish_seen_subcommand_from config' -a init -d 'Write a config file listing every option'
complete -c howtfdoi -n '__fish_seen_subcommand_from config' -a update -d 'Add options from newer releases'
complete -c howtfdoi -n '__fish_seen_subcommand_from config' -a example -d 'Print the full config file'
complete -c howtfdoi -n '__fish_seen_subcommand_from config' -a path -d 'Print the config file location'
`
}

// runCompletion prints the shell completion script for the requested shell.
func runCompletion(shell string) {
	switch strings.ToLower(shell) {
	case "bash":
		fmt.Print(completionBash())
	case "zsh":
		fmt.Print(completionZsh())
	case "fish":
		fmt.Print(completionFish())
	default:
		fmt.Fprintf(os.Stderr, "Error: unknown shell %q — supported: bash, zsh, fish\n", shell)
		os.Exit(1)
	}
}
