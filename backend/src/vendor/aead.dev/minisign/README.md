[![Go Reference](https://pkg.go.dev/badge/aead.dev/minisign.svg)](https://pkg.go.dev/aead.dev/minisign)
![Github CI](https://github.com/aead/minisign/actions/workflows/go.yml/badge.svg?branch=main)
[![latest](https://badgen.net/github/tag/aead/minisign)](https://github.com/aead/minisign/releases/latest)

# minisign

minisign is a dead simple tool to sign files and verify signatures.

```
$ minisign -G
Please enter a password to protect /home/user/.minisign/minisign2.key.

Password: 
Password (one more time): 
Deriving a key from the password in order to encrypt the secret key... done

The secret key was saved as /home/user/.minisign/minisign2.key - Keep it secret!
The public key was saved as minisign2.pub - That one can be public.

Files signed using this key pair can be verified with the following command:

minisign -Vm <file> -P U0yhWxa3F68jMZBNyt3OGJDQ2YlQYZsdKXzYKbC8gF6A8HEMVlWjOr1S

minisign 0.12 and earlier can't verify signatures made with this key pair.
If you also have an Ed25519 key (minisign.key), you can still use it with -E.
Without -E, minisign2.key is used by default.
```
```
$ minisign -Sm message.txt
Password (/home/user/.minisign/minisign2.key): 
Deriving a key from the password in order to decrypt the secret key... done
```
```
$ minisign -Vm message.txt
Signature and comment signature verified
Trusted comment: timestamp:1614718943	file:message.txt	hashed
```

This is a Go implementation of the [original C implementation](https://github.com/jedisct1/minisign) by [Frank Denis](https://github.com/jedisct1).

## Usage

```
Usage:
    minisign -G [-E] [-f] [-c <comment>] [-p <pubKey>] [-s <secKey>] [-W]
    minisign -R [-E | -s <secKey>] [-p <pubKey>] [-f]
    minisign -C [-E | -s <secKey>] [-W]
    minisign -S [-l] [-x <signature>] [-E | -s <secKey>] [-c <comment>] [-t <comment>] -m <file> [<file>...]
    minisign -V [-H] [-x <signature>] [-p <pubKey> | -P <pubKey>] [-o] [-q | -Q] -m <file>

Options:
    -G               Generate a new public/secret key pair. Uses SLH-DSA unless -E is given.
    -R               Re-create a public key file from a secret key.
    -C               Change or remove the password of the secret key.
    -S               Sign files with a secret key.
    -V               Verify files with a public key.
    -E               Use an Ed25519 key instead of an SLH-DSA key.
    -l               Combined with -S, sign with the legacy Ed25519 format.
    -m <file>        The file to sign or verify. -S also signs the other files on the command line.
    -o               Combined with -V, output the file after verification.
    -H               Combined with -V, reject legacy (non-prehashed) signatures.
    -p <pubKey>      Public key file (default: ./minisign2.pub or ./minisign.pub)
    -P <pubKey>      Public key as base64 string
    -s <secKey>      Secret key file (default: minisign2.key in $MINISIGN_CONFIG_DIR, or
                     ~/.minisign if that is unset; minisign.key if minisign2.key is missing)
    -W               Do not encrypt/decrypt the secret key with a password.
    -x <signature>   Signature file (default: <file>.minisig2 or <file>.minisig)
    -c <comment>     Add a one-line untrusted comment.
    -t <comment>     Add a one-line trusted comment.
    -q               Quiet mode. Suppress output.
    -Q               Pretty quiet mode. Combined with -V, only print the trusted comment.
    -f               Combined with -G or -R, overwrite any existing public/secret key pair.
    -v               Print version information.
```

## Keys and signature files

- `minisign2.key` and `minisign2.pub` hold an SLH-DSA-SHA2-128s key pair. `-G` creates them by default. Their signatures are `<file>.minisig2`.
- `minisign.key` and `minisign.pub` hold an Ed25519 key pair. `-G -E` creates them. Their signatures are `<file>.minisig`, and so are the legacy signatures of `-S -l`.
- Secret keys are read from the directory in `$MINISIGN_CONFIG_DIR`. If that variable is unset or empty, the directory is `~/.minisign`. The home directory is `HOME`. On Windows, if `HOME` is unset, it is `USERPROFILE`, or else `HOMEDRIVE` followed by `HOMEPATH`. If the home directory is empty and `MINISIGN_CONFIG_DIR` is unset or empty, `-G`, `-R`, `-C` and `-S` fail unless `-s` is given. If the home directory is unset, the default key files are in the current directory, as in minisign 2.0.
- Without `-s`, `-S`, `-R` and `-C` use `minisign2.key`. They use `minisign.key` if `minisign2.key` is missing, and always with `-E`. `-S -l` also uses `minisign.key`.
- Without `-p` or `-P`, `-V` reads `./minisign2.pub`. It reads `./minisign.pub` if `minisign2.pub` is missing.
- The default trusted comment is `timestamp:<Unix time>`, a tab, `file:<base name of the file>`, and a tab and `hashed`. Legacy signatures (`-l`) leave out `hashed`.

Minisign 0.12 and earlier can't verify SLH-DSA signatures. To make signatures that they can verify, create an Ed25519 key with `-E`.

## Changes for existing users

- `-G` creates SLH-DSA keys. Use `-E` to create an Ed25519 key pair, as before.
- `-S` and `-V` use the `minisign2` files when they exist, and the `minisign` files otherwise.
- `-V -o` writes the status to stderr, so stdout carries only the file. With SLH-DSA and prehashed Ed25519 signatures, `-V -o` needs a file it can read again. If the message comes from a pipe, `-V -o` prints no result and exits with status 2. Unlike minisign 2.0, legacy Ed25519 signatures also work from a pipe.
- `-S` signs the file given with `-m` and the other files on the command line, as in `minisign -S -m a.txt b.txt`. Without `-m`, `-S` is a usage error. A non-empty `-x` works with one file only.
- An option given more than once, such as `-m a.txt -m b.txt`, is a usage error, as in minisign 2.0.
- `-S` with `-p` or `-P` checks that the public key matches the secret key before it writes the signature.
- `-G` and `-C` read a new password twice, unless `-W` is given. `-S`, `-R` and `-C` read the password of an encrypted key once. When stdin is not a terminal, each password is one line of stdin. As in minisign 2.0, a password longer than 1023 bytes is cut, and a zero byte ends the password. After each password prompt, stderr gets `(empty)` if the password is empty, `(truncated to 1023 characters)` if the password line has no newline within its first 1023 bytes, or only a newline otherwise. That is the case when 1023 or more bytes come before the newline, or a zero byte comes before it. If the input ends before the newline, the line is cut only if it has at least 1023 bytes.
- Public key and signature files are read as minisign 2.0 reads them. The first line of a public key file can hold any text, and lines after the key, after the trusted comment of an SLH-DSA signature, or after the comment signature of an Ed25519 signature are ignored. CRLF line endings and a missing final newline are accepted. A public key file with only the key line is rejected. Secret key files are still read strictly.
- New Ed25519 key files are written as minisign 2.0 writes them. The public key comment is `untrusted comment: minisign public key <key ID>`, without a colon after `key` and with a 16-digit key ID, and both key files end with a newline. Key files in the old format still work.
- `-c` must be a single line. `-t` must be printable text. The default trusted comment is checked the same way.
- An empty `-c`, `-t` or `-x` is the same as leaving the option out, so the default comment or signature file name is used.
- `-S -x` and `-G -p` no longer create missing directories. `-G` creates the directory that holds the secret key file, with mode 0700, but not its parents. If the parents are missing, `-G` prints a warning and fails. The directory of the public key file must exist. New signature and public key files get mode 0666 less the umask, as in minisign 2.0. With `-f`, an existing key file keeps its mode. `-C` keeps the mode of the secret key too.
- `-C` and `-G -f` write the new secret key to a new file, which is then renamed over the old one. A failed write leaves the old key unchanged. A read-only secret key is an error, as in minisign 2.0. Because the key file is replaced by a new file:
  - A hard link to the old key file, which is another name for the same file, keeps the old key. The new file belongs to the user who runs the command.
  - If minisign is interrupted during the write, for example by Ctrl-C, a temporary file with the new key can remain next to the key file. Its name starts with `.minisign-`.
- The secret key is written in place, as in minisign 2.0, when its directory does not allow a new file to be created, or when the key is not a regular file, such as a FIFO or a device. A failed write can then leave the key truncated.
- `-v` prints `minisign 2.0.0 [Go]`. The number is the minisign version whose behavior this implementation matches, so scripts that check it see the same version as with minisign 2.0. Before, `-v` printed the version of this implementation and the platform, such as `minisign v0.3.0 on linux-amd64`.
- Exit status: 0 on success. 1 if a verification fails, or if `-G` or `-R` would overwrite a key file without `-f`. 2 for usage errors and all other errors.

## Installation

With an up-to-date Go toolchain:
```
go install aead.dev/minisign/cmd/minisign@latest
```

On windows, linux and macOS, you can also use the pre-built binaries:
| OS        | ARCH    | Latest Release                                                                                                         |
|:---------:|:-------:|:-----------------------------------------------------------------------------------------------------------------------|
| Linux     | amd64   | [minisign-linux-amd64.tar.gz](https://github.com/aead/minisign/releases/download/v0.3.0/minisign-linux-amd64.tar.gz)   |
| Linux     | arm64   | [minisign-linux-arm64.tar.gz](https://github.com/aead/minisign/releases/download/v0.3.0/minisign-linux-arm64.tar.gz)   |
| MacOS     | arm64   | [minisign-darwin-arm64.tar.gz](https://github.com/aead/minisign/releases/download/v0.3.0/minisign-darwin-arm64.tar.gz) |
| Windows   | amd64   | [minisign-windows-amd64.zip](https://github.com/aead/minisign/releases/download/v0.3.0/minisign-windows-amd64.zip)     |

From source:
1. Clone the repository
   ```
   git clone https://aead.dev/minisign && cd minisign
   ```
2. Build the binary
   ```
   make build
   ```

## Library

```Go
import "aead.dev/minisign" 
```

The following example generates a minisign public/private key pair, signs a message and verifies the message signature.

```Go
package main

import (
	"crypto/rand"
	"log"

	"aead.dev/minisign"
)

func main() {
	var message = []byte("Hello World!")

	publicKey, privateKey, err := minisign.GenerateKey(rand.Reader)
	if err != nil {
		log.Fatalln(err)
	}

	signature := minisign.Sign(privateKey, message)
	
	if !minisign.Verify(publicKey, message, signature) {
		log.Fatalln("signature verification failed")
	}
	log.Println(string(message))
}
```

- `GenerateKey` returns an SLH-DSA-SHA2-128s key pair, the default key type of minisign 2.0.
- `GenerateEdDSAKey` returns an Ed25519 key pair.
- `Signature.Signature` is a `[]byte`. It holds 7856 bytes for an SLH-DSA signature and 64 bytes for an Ed25519 signature.

For more examples visit the package [documentation](https://pkg.go.dev/aead.dev/minisign).
