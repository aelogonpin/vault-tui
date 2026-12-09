# vault-tui

[English](README.en.md) · **Español**

Interfaz de terminal (Bubble Tea) para explorar y gestionar secretos en
motores KV v2 de HashiCorp Vault: navegar motores y carpetas, ver los pares
clave/valor de un secreto y su historial de versiones, crear secretos,
guardar ediciones como versiones nuevas, renombrar secretos y carpetas, y
borrar (de forma recuperable o destruyendo para siempre). También da de alta
AppRoles para External Secrets Operator, y todo se puede hacer además con
comandos sueltos desde la CLI. La interfaz está en español y en inglés (ver
[Idioma](#idioma)).

¿Buscas una explicación paso a paso? Mira la [guía de uso](docs/GUIA_USO.md).

![vault-tui: navegar secretos, mostrar valores, historial de versiones y editor](docs/images/tui.gif)

| Vista de un secreto | Historial de versiones | Editor |
|---|---|---|
| ![Vista de un secreto](docs/images/secret.png) | ![Historial de versiones](docs/images/versions.png) | ![Editor clave/valor](docs/images/editor.png) |

> Todas las capturas y grabaciones usan un `vault server -dev` desechable
> con datos inventados. Se generan con [`docs/demo/record.sh`](docs/demo/record.sh)
> y [VHS](https://github.com/charmbracelet/vhs).

## Requisitos

- Go 1.26+ (con Homebrew: `brew install go`)
- Acceso por red a tu servidor Vault
- Alguno de los métodos de auth de abajo activado en ese Vault

## Compilar

```sh
go build -o vault-tui .
```

## Instalar una release ya compilada

Cada release publicada en este repo (`vX.Y.Z`) lanza un workflow de GitHub
Actions que compila binarios para Linux, macOS y Windows (amd64 y arm64;
Windows solo amd64) y los adjunta, junto con un `checksums.txt`, a la
release de GitHub. Descarga el archivo de tu plataforma desde la página de
[Releases](../../releases), descomprímelo y ejecuta el binario `vault-tui`
(o `vault-tui.exe`) directamente — no hace falta tener Go.

## Arrancar

```sh
./vault-tui --addr https://vault.example.com
```

O usa variables de entorno en lugar de flags:

| Flag           | Variable de entorno   | Por defecto | Notas                                  |
|----------------|-----------------------|-------------|-----------------------------------------|
| `--addr`       | `VAULT_ADDR`          | —           | obligatorio                             |
| `--namespace`  | `VAULT_NAMESPACE`     | —           | solo Vault Enterprise                   |
| `--auth-method`| `VAULT_AUTH_METHOD`   | `oidc`      | `oidc`, `token`, `userpass` o `ldap`    |
| `--version`    | —                     | —           | muestra la versión, el autor y la URL del repo, y sale |
| `--lang`       | `VAULT_TUI_LANG`      | según `LANG` | idioma de la interfaz: `es` o `en`     |
| `--debug-log`  | `VAULT_TUI_DEBUG_LOG` | —           | escribe logs de depuración (teclas, resultados del filtro, errores) en este fichero — la TUI ocupa la terminal, así que es la única forma de ver los logs mientras se ejecuta |

### `--auth-method=oidc` (por defecto)

| Flag           | Variable de entorno | Por defecto | Notas                                  |
|----------------|---------------------|-------------|-----------------------------------------|
| `--oidc-mount` | `VAULT_OIDC_MOUNT`  | `oidc`      | ruta del método de auth OIDC — pregunta a quien administre Vault si no la sabes |
| `--oidc-role`  | `VAULT_OIDC_ROLE`   | —           | déjalo vacío para usar el rol por defecto del método |
| `--oidc-port`  | `VAULT_OIDC_PORT`   | `8250`      | puerto local del callback OIDC; si está ocupado prueba 8251-8259 |

Abre el navegador en tu proveedor OIDC, espera la redirección en un
callback local (`localhost`) y la cambia por un token de Vault.

### `--auth-method=token`

| Flag       | Variable de entorno | Por defecto | Notas                                 |
|------------|---------------------|-------------|----------------------------------------|
| `--token`  | `VAULT_TOKEN`       | —           | obligatorio; un token de Vault que ya tengas |

Usa el token tal cual (después de validarlo con un self-lookup), sin paso
de login interactivo. Útil si ya tienes un token de otra herramienta o de
otro método de auth.

### `--auth-method=userpass` / `--auth-method=ldap`

| Flag               | Variable de entorno    | Por defecto | Notas                                |
|--------------------|------------------------|-------------|---------------------------------------|
| `--username`       | `VAULT_USERNAME`       | —           | se pide por terminal si está vacío    |
| `--password`       | `VAULT_PASSWORD`       | —           | se pide (oculta, sin eco) si está vacía — en máquinas compartidas es mejor que te la pida, porque el flag y la variable son visibles para otros procesos locales (`ps`, `/proc`) |
| `--userpass-mount` | `VAULT_USERPASS_MOUNT` | `userpass`  | ruta del método de auth userpass      |
| `--ldap-mount`     | `VAULT_LDAP_MOUNT`     | `ldap`      | ruta del método de auth LDAP          |

Hace login contra el método `userpass` o `ldap` de Vault con usuario y
contraseña.

Al arrancar, sea cual sea el método, la app reutiliza primero el token
guardado en `~/.vault-token` si sigue siendo válido (el mismo fichero que
usa la CLI oficial de `vault`, así que comparten token) y solo si no, hace
el login del método elegido. El token de un login nuevo se guarda de vuelta
en `~/.vault-token`.

### Idioma

La TUI, la ayuda y los mensajes de la CLI y los avisos de login están en
español y en inglés. El idioma se elige por este orden: `--lang`,
`VAULT_TUI_LANG` y después el idioma del sistema (`LC_ALL`, `LC_MESSAGES`,
`LANG`; cualquier `es*` es español). En cualquier otro caso, inglés.

```sh
./vault-tui --lang es                     # TUI en español
VAULT_TUI_LANG=es ./vault-tui kv ls acme/ # mensajes de la CLI en español
```

Lo pensado para scripts no se traduce nunca: la salida `--json`, las
líneas `clave: valor` de `approle`, las claves de los secretos y las rutas
de Vault salen igual en cualquier idioma. Los atajos de teclado tampoco
cambian.

## Atajos de teclado

| Pantalla        | Teclas                                                                |
|-----------------|-----------------------------------------------------------------------|
| Motores         | `↑/↓` navegar • `enter` abrir • `a` gestor de AppRole • `/` filtrar • `q` salir |
| Gestor de AppRole | `tab`/`↑/↓` moverse • `enter` siguiente campo / ejecutar acción • `1`–`7` ejecutar acción • `ctrl+p` elegir cliente • `m` mostrar/ocultar secret_id • `esc` volver |
| Editor de políticas | escribir para editar • `ctrl+s` guardar • `ctrl+r` volver a la plantilla por defecto • `esc` cancelar |
| Navegación      | `enter` abrir • `n` secreto nuevo • `N` carpeta nueva • `e` editar (versión nueva, solo secretos) • `c` copiar • `x` mover (secretos o carpetas enteras) • `r` renombrar • `d`/`D` borrar/destruir (solo secretos) • `esc`/`backspace` subir un nivel |
| Navegación (copia/movimiento en curso) | `p` pegar en la carpeta actual • `esc` cancelar — las teclas de navegación (`enter`, `backspace`/`h`, incluso cambiar de motor) funcionan como siempre para que llegues a cualquier destino |
| Vista de un secreto | `m` mostrar/ocultar valores • `e` editar • `c` copiar • `x` mover • `v` historial de versiones • `r` renombrar • `d` borrar • `D` destruir • `esc` volver |
| Lista de versiones | `↑/↓` navegar • `enter` ver esa versión (solo lectura) • `esc` volver |
| Editor          | escribir para editar • `tab`/`shift+tab` cambiar de campo • `↑/↓` fila • `ctrl+n` añadir fila • `ctrl+x` quitar fila • `ctrl+s` guardar • `esc` cancelar |
| Renombrar / nombre nuevo | escribir • `enter` confirmar • `esc` cancelar               |
| Confirmación    | `y` confirmar • `n`/`esc` cancelar                                    |

`ctrl+c` sale desde cualquier pantalla, incluso a mitad de una edición con
un campo de texto activo: es la salida que siempre funciona. `q` también
sale, pero solo en las pantallas de navegación (motores, carpetas, vista de
un secreto) y nunca con un campo activo, para que se pueda escribir en
cualquier otro sitio. El filtro `/` busca por subcadena (no difuso), y
mientras está activo todas las teclas van al filtro, no a atajos como
`n`/`e`/`r`/`d`.

La línea de ayuda de la navegación solo enseña los atajos que valen para lo
que tienes seleccionado: `e`/`d`/`D` desaparecen con una carpeta
seleccionada, porque editar y borrar solo se aplican a secretos. `r`
(renombrar) sale en los dos casos.

## Modo línea de comandos (sin TUI)

![vault-tui approle setup y comandos kv](docs/images/cli.gif)

Todo lo que hace la TUI se puede lanzar de una vez, para scripts, CI o
simplemente para ir más rápido. Es el mismo binario, con dos grupos de
comandos que aceptan los mismos flags de conexión y login que la TUI
(`--addr`, `--auth-method`, `--token`, ... o sus variables `VAULT_*`) y
reutilizan el `~/.vault-token` guardado:

```sh
vault-tui approle <comando> [flags]    # alta de AppRole / ESO
vault-tui kv <comando> [flags] <args>  # secretos
```

Los resultados van a stdout (añade `--json` para una salida legible por
máquinas); el progreso (`✓ ...`) y los errores van a stderr. Códigos de
salida: `0` OK, `1` error, `2` uso incorrecto. `vault-tui <grupo> -h` y
`vault-tui <grupo> <comando> -h` listan todos los flags. Los flags pueden ir
antes o después de las rutas.

### `vault-tui approle`

| Comando | Qué hace |
|---|---|
| `setup` | Todo de una vez: activar auth + TTL, política, rol, role-id, secret-id nuevo y login de prueba. Con `--save-to <motor>/<ruta>` también guarda las credenciales. |
| `enable` | Activa el método de auth approle (si falta) y ajusta su lease TTL |
| `policy` | Escribe la política a partir de la plantilla ESO por defecto o de `--policy-file`. `--print` solo la muestra. |
| `role` | Crea o actualiza el rol |
| `role-id` | Muestra el role-id |
| `secret-id` | Genera un secret-id nuevo (`--test`, `--save-to`) |
| `test` | Hace login con `--role-id` (por defecto se lee del rol) y el secret-id de `VAULT_SECRET_ID` (o `--secret-id`), muestra el token y lo revoca |
| `clients` | Lista los motores KV v2 y los métodos de auth approle |

`--client` es obligatorio (salvo en `clients`). `--auth-path`, `--role`,
`--policy`, `--kv-mount`, `--ttl` y `--mount-ttl` cambian los valores por
defecto, igual que en el formulario de la TUI. Una política que ya existe
**se conserva** salvo que pases `--overwrite-policy`, así que volver a
lanzar `setup` nunca pisa una política personalizada. Como en la TUI, las
credenciales solo se guardan en KV si indicas `--save-to`.

```sh
# Cliente nuevo de principio a fin
vault-tui approle setup --client acme --save-to acme/approle

# Renovar el secret-id, probarlo y guardarlo
vault-tui approle secret-id --client acme --test --save-to acme/approle

# Revisar la política antes de aplicarla
vault-tui approle policy --client acme --print > acme.hcl
vault-tui approle policy --client acme --policy-file acme.hcl --overwrite-policy
```

### `vault-tui kv`

Las rutas son `<motor>/<ruta>`. Una `/` al final indica una carpeta.

| Comando | Qué hace |
|---|---|
| `mounts` | Lista los motores KV |
| `ls <motor>[/<carpeta>/]` | Lista una carpeta |
| `get <ruta>` | Muestra un secreto. `--version N`, y `--field CLAVE` muestra solo ese valor en bruto |
| `put <ruta> k=v ...` | Escribe una versión nueva. `k=@fichero` lee un fichero. `--merge` conserva el resto de claves (por defecto se reemplazan, como en el editor de la TUI). Los valores se interpretan como JSON cuando se puede, igual que en el editor. |
| `versions <ruta>` | Historial de versiones |
| `mkdir <carpeta>` | Carpeta vacía (escribe un marcador `.keep`) |
| `rename <ruta> <nombre-nuevo>` | Renombra un secreto, o una carpeta si acaba en `/`. Solo cambia el último segmento. |
| `cp <origen> <carpeta-destino>` | Copia un secreto o una carpeta entera (`origen/`) dentro de una carpeta, manteniendo su nombre. Funciona entre motores. |
| `mv <origen> <carpeta-destino>` | Igual que `cp`, y después borra el origen (solo si todas las copias han ido bien) |
| `delete <ruta>` | Borra la última versión de forma recuperable |
| `destroy <ruta> --yes` | Elimina para siempre un secreto y todas sus versiones |

Las reglas de seguridad son las mismas que en la TUI. `rename`/`cp`/`mv` no
sobrescriben un destino que ya existe sin `--force`. Una carpeta no se
puede copiar ni mover dentro de sí misma. No se pueden borrar ni destruir
carpetas. `destroy` necesita `--yes`.

```sh
vault-tui kv ls acme/apps/
vault-tui kv get acme/approle --field VAULT-ROLE-ID
vault-tui kv put acme/app/db user=app password=@./pass.txt port=5432
vault-tui kv mv acme/old-folder/ other-client/imported/
```

## Decisiones de diseño y limitaciones

- **Solo se admiten motores KV v2.** Los KV v1 salen en la lista de motores
  pero no se pueden abrir: v1 no tiene historial de versiones, que es buena
  parte de la gracia de esta app.
- **Renombrar es copiar + borrar, no es atómico.** El motor KV v2 de Vault
  no tiene renombrado nativo. Renombrar un secreto o una carpeta lee los
  datos actuales, los escribe en la ruta nueva (que empieza un historial de
  versiones nuevo) y luego borra los metadatos de la ruta vieja. El
  historial antiguo se pierde — la app avisa antes de confirmar. Si el
  renombrado de una carpeta falla a medias, el error dice cuántos secretos
  se movieron ya para que puedas terminarlo o deshacerlo a mano.
- **Renombrar solo cambia el último nombre, nunca la ruta padre.** El
  prompt enseña la ruta padre como un prefijo fijo que no se puede editar:
  solo escribes el último segmento. Es a propósito: como renombrar es en
  realidad mover (copiar + borrar), dejar editar la ruta entera hacía
  demasiado fácil mandar sin querer un secreto, o una carpeta entera, a
  otro sitio y borrar cosas por accidente.
- **Los valores aceptan texto o JSON.** El campo de valor intenta primero
  interpretar lo que escribes como JSON (números, `true`/`false`, `null`,
  objetos, arrays); lo que no es JSON válido se guarda como texto. Una
  etiqueta junto a cada fila (`texto`, `json·number`, `json·object`, ...)
  indica cómo se va a guardar. Un secreto de texto cuyo valor parece JSON
  (p. ej. `"12345"`) se muestra entre comillas para que, si lo vuelves a
  guardar sin tocarlo, no cambie de tipo sin avisar — pon tú las
  `"comillas"` para forzar que se quede como texto.
- **Los valores salen enmascarados por defecto en la vista de un
  secreto.** Todos se muestran como `••••••••` hasta que pulsas `m`. Se
  vuelven a ocultar cada vez que abres un secreto o cambias de versión — el
  editor sí muestra los valores reales, porque los necesitas para editar.
- **Copiar (`c`) y mover (`x`) funcionan con secretos o carpetas enteras,
  y entre motores.** `c` o `x` sobre lo seleccionado lo deja preparado;
  luego navegas — a donde quieras, incluso a otro motor KV v2 al que tenga
  acceso tu token (p. ej. el de otro cliente) — y `p` lo pega en la carpeta
  que estés viendo, con su nombre original. `esc` cancela. Con una carpeta
  es recursivo: cada secreto que haya dentro se copia a la misma ruta
  relativa en el destino, y `x` solo borra los originales cuando todos se
  han copiado bien (si falla a medias, el error dice cuántos se movieron
  para que puedas terminar o deshacer a mano, igual que al renombrar una
  carpeta). Pegar una carpeta dentro de sí misma o de una de sus
  subcarpetas está prohibido, porque al borrar el origen se borraría
  también la copia recién hecha. Si en el destino ya hay algo con la misma
  ruta, te pide confirmación antes de sobrescribirlo (como versión nueva
  allí — los datos anteriores no se destruyen, solo quedan como versión
  antigua).
- **`d` frente a `D`:** la minúscula borra la última versión de forma
  recuperable (con la CLI/API de Vault — esta app todavía no tiene
  undelete). La mayúscula destruye para siempre el secreto y todo su
  historial de versiones. No hay borrado masivo de carpetas: se ha dejado
  fuera a propósito para que no sea fácil cargarse un árbol entero sin
  querer.
- **Las "carpetas vacías" son un secreto marcador.** En Vault KV v2 no
  existen las carpetas como objeto — `LIST` solo muestra prefijos que
  tienen al menos un secreto real dentro. `N` (carpeta nueva) lo resuelve
  escribiendo un pequeño secreto `.keep` dentro de la ruta nueva, y por eso
  aparece en los listados. Se muestra con la etiqueta "marcador — se puede
  borrar sin problema" y se comporta como cualquier otro secreto: bórralo
  cuando hayas añadido uno real, o déjalo, no molesta.

## Gestor de AppRole (`a` en la pantalla de motores)

![Gestor de AppRole: elegir cliente, escribir la política, crear el rol, generar un secret-id y probar el login](docs/images/approle.gif)

| Selector de clientes (`ctrl+p`) | Editor de políticas | Resultado |
|---|---|---|
| ![Selector de clientes](docs/images/picker.png) | ![Editor de políticas](docs/images/policy.png) | ![Gestor de AppRole después de un login de prueba](docs/images/approle-manager.png) |

Da de alta y mantiene el AppRole de un cliente para External Secrets
Operator, sustituyendo los pasos a mano de `vault auth enable` /
`vault policy write` / `vault write .../secret-id`. Escribe el nombre del
**Cliente**; el resto de campos se derivan de él (se ven en gris) y se
pueden cambiar.

¿No recuerdas el nombre exacto del cliente? Pulsa `ctrl+p` para elegirlo
de una lista filtrable (`/`) con todos los motores KV v2 y métodos de auth
approle del servidor. Cada entrada lleva la etiqueta `kv` y/o `approle ✓`,
para ver de un vistazo qué clientes ya tienen AppRole. Al elegir un
cliente se borran la ruta de auth, el rol, la política y el motor KV que
hubieras escrito para el anterior (los TTL se mantienen).

| Campo     | Por defecto       |
|-----------|-------------------|
| Ruta auth | `<cliente>`       |
| Rol       | `eso-<cliente>`   |
| Política  | `<cliente>`       |
| Motor KV  | `<cliente>`       |
| TTL rol   | `2160h` (token_ttl, token_max_ttl, secret_id_ttl) |
| TTL motor | `2184h` (lease TTL por defecto/máximo del método de auth) |

Las acciones se hacen de arriba abajo, como un asistente, para un cliente
nuevo, o de una en una (p. ej. solo la **5** cuando hay que renovar un
secret-id):

1. **Activar auth AppRole + ajustar TTL**: monta `approle` en la ruta de
   auth si aún no existe (si en esa ruta hay otro tipo de auth, da error) y
   fija sus lease TTL.
2. **Crear / editar política**: abre la política existente o, si no
   existe, la plantilla ESO por defecto (login, `<kv>/data/*` y gestión de
   su propio secret-id). Revísala y guarda con `ctrl+s`.
3. **Crear / actualizar rol**: asociado a la política, con usos ilimitados
   del secret-id.
4. **Mostrar role-id**.
5. **Generar secret-id nuevo**: también lee el role-id. Los secret-id
   anteriores siguen valiendo hasta que caducan. Vault no devuelve un
   secret-id más tarde, así que guárdalo o cópialo antes de salir. Sale
   enmascarado hasta que pulsas `m`.
6. **Probar login**: hace login con role-id + secret-id en un cliente
   aparte (tu sesión no se toca), muestra las políticas y el TTL del token
   y después **revoca el token de prueba**, para que la comprobación no
   deje un token de 90 días por ahí.
7. **Guardar role-id + secret-id en KV…**: no se guarda nada
   automáticamente. Tú eliges el destino `<motor>/<ruta>` (se sugiere
   `<kv>/approle`). Escribe `VAULT-ROLE-ID` y `VAULT-ROLE-SECRET` como
   versión nueva, conservando las demás claves que ya tuviera ese secreto.

Toda escritura pasa por una confirmación. Tu token necesita permisos sobre
`sys/auth`, `sys/policies/acl` y el método de auth (normalmente, un token
de administrador).

## Estructura del proyecto

```
main.go                    flags/entorno, arranque del login, lanza la TUI
internal/vault/
  config.go                struct Config (dirección, namespace, montaje/rol OIDC)
  client.go                cliente de la API de Vault + caché del token
  oidc.go                  login OIDC por navegador
  kv.go                    operaciones KV v2: listar, leer, escribir, borrar, renombrar
  approle.go               AppRole: activar auth, plantilla de política, rol, role-id/secret-id, login de prueba
internal/i18n/
  i18n.go                  detección del idioma y traducción (T/N)
  es.go                    catálogo en español (un test comprueba que cubre todos los mensajes)
internal/cli/
  conn.go                  flags comunes de conexión y login
  approle.go / kv.go       subcomandos `approle` y `kv` sin interfaz
internal/tui/
  model.go                 modelo raíz de Bubble Tea, máquina de estados de pantallas
  mounts.go / browse.go / secret.go   pantallas de lectura y navegación
  editor.go / newname.go / rename.go / confirm.go   pantallas de escritura
  approle.go               gestor de AppRole, editor de políticas y guardado en KV
  items.go                 list.Item para motores, entradas y versiones
  messages.go              constructores de tea.Cmd + tipos de mensajes de resultado
  styles.go                estilos de lipgloss
```

## Posibles siguientes pasos

- Interfaz para recuperar (undelete) o volver a versiones anteriores
- Edición de metadatos personalizados (etiquetas, TTL)
- Borrado recursivo de carpetas (descartado por ahora a propósito — ver arriba)
