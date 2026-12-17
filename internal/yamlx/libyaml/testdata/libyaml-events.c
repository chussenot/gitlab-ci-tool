/*
 * Prints the events and the error of C libyaml for each YAML file given, in
 * the format of TestLibyamlDifferential, to <file>.libyaml.txt next to it.
 * It is the oracle for what Psych does not expose: event marks with their
 * character index, and the problem mark, context mark and problem value of
 * an error.
 *
 * Build and run (with the libyaml 0.2.5 headers and library installed):
 *
 *   cc -o /tmp/libyaml-events internal/yamlx/libyaml/testdata/libyaml-events.c -lyaml
 *   /tmp/libyaml-events /tmp/corpus/*.yml
 *   LIBYAML_C_DIR=/tmp/corpus go test ./internal/yamlx/libyaml -run LibyamlDifferential
 *
 * The encoding is set to UTF-8 explicitly, as Psych does for a UTF-8 string.
 */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <yaml.h>

static void mark(FILE *out, yaml_mark_t m)
{
    fprintf(out, " %zu:%zu:%zu", m.index, m.line, m.column);
}

static void str(FILE *out, const char *name, const unsigned char *s, size_t n)
{
    size_t i;
    fprintf(out, " %s=", name);
    if (!s) {
        fprintf(out, "-");
        return;
    }
    fputc('"', out);
    for (i = 0; i < n; i++) {
        unsigned char c = s[i];
        if (c == '"' || c == '\\' || c < 0x20 || c >= 0x7f)
            fprintf(out, "\\x%02x", c);
        else
            fputc(c, out);
    }
    fputc('"', out);
}

static void run(const char *path)
{
    FILE *in = fopen(path, "rb");
    char outpath[4096];
    FILE *out;
    unsigned char *data;
    long size;
    yaml_parser_t parser;
    yaml_event_t event;
    int done = 0;

    if (!in) { perror(path); exit(1); }
    fseek(in, 0, SEEK_END);
    size = ftell(in);
    fseek(in, 0, SEEK_SET);
    data = malloc(size + 1);
    if (fread(data, 1, size, in) != (size_t)size) { perror(path); exit(1); }
    fclose(in);

    snprintf(outpath, sizeof outpath, "%.*s.libyaml.txt", (int)(strlen(path) - 4), path);
    out = fopen(outpath, "w");
    if (!out) { perror(outpath); exit(1); }

    yaml_parser_initialize(&parser);
    yaml_parser_set_encoding(&parser, YAML_UTF8_ENCODING);
    yaml_parser_set_input_string(&parser, data, size);
    while (!done) {
        if (!yaml_parser_parse(&parser, &event)) {
            fprintf(out, "ERR kind=%d", parser.error);
            str(out, "problem", (const unsigned char *)parser.problem,
                parser.problem ? strlen(parser.problem) : 0);
            mark(out, parser.problem_mark);
            fprintf(out, " offset=%zu value=%d", parser.problem_offset, parser.problem_value);
            str(out, "context", (const unsigned char *)parser.context,
                parser.context ? strlen(parser.context) : 0);
            mark(out, parser.context_mark);
            fputc('\n', out);
            break;
        }
        fprintf(out, "%d", event.type);
        mark(out, event.start_mark);
        mark(out, event.end_mark);
        switch (event.type) {
        case YAML_ALIAS_EVENT:
            str(out, "anchor", event.data.alias.anchor, strlen((char *)event.data.alias.anchor));
            break;
        case YAML_SCALAR_EVENT:
            str(out, "anchor", event.data.scalar.anchor,
                event.data.scalar.anchor ? strlen((char *)event.data.scalar.anchor) : 0);
            str(out, "tag", event.data.scalar.tag,
                event.data.scalar.tag ? strlen((char *)event.data.scalar.tag) : 0);
            str(out, "value", event.data.scalar.value, event.data.scalar.length);
            fprintf(out, " plain=%d quoted=%d style=%d", event.data.scalar.plain_implicit,
                    event.data.scalar.quoted_implicit, event.data.scalar.style);
            break;
        case YAML_SEQUENCE_START_EVENT:
            str(out, "anchor", event.data.sequence_start.anchor,
                event.data.sequence_start.anchor ? strlen((char *)event.data.sequence_start.anchor) : 0);
            str(out, "tag", event.data.sequence_start.tag,
                event.data.sequence_start.tag ? strlen((char *)event.data.sequence_start.tag) : 0);
            fprintf(out, " implicit=%d style=%d", event.data.sequence_start.implicit,
                    event.data.sequence_start.style);
            break;
        case YAML_MAPPING_START_EVENT:
            str(out, "anchor", event.data.mapping_start.anchor,
                event.data.mapping_start.anchor ? strlen((char *)event.data.mapping_start.anchor) : 0);
            str(out, "tag", event.data.mapping_start.tag,
                event.data.mapping_start.tag ? strlen((char *)event.data.mapping_start.tag) : 0);
            fprintf(out, " implicit=%d style=%d", event.data.mapping_start.implicit,
                    event.data.mapping_start.style);
            break;
        case YAML_DOCUMENT_START_EVENT:
            fprintf(out, " implicit=%d", event.data.document_start.implicit);
            if (event.data.document_start.version_directive)
                fprintf(out, " version=%d.%d", event.data.document_start.version_directive->major,
                        event.data.document_start.version_directive->minor);
            {
                yaml_tag_directive_t *t;
                for (t = event.data.document_start.tag_directives.start;
                     t != event.data.document_start.tag_directives.end; t++) {
                    str(out, "handle", t->handle, strlen((char *)t->handle));
                    str(out, "prefix", t->prefix, strlen((char *)t->prefix));
                }
            }
            break;
        case YAML_DOCUMENT_END_EVENT:
            fprintf(out, " implicit=%d", event.data.document_end.implicit);
            break;
        case YAML_STREAM_START_EVENT:
            fprintf(out, " encoding=%d", event.data.stream_start.encoding);
            break;
        default:
            break;
        }
        fputc('\n', out);
        done = (event.type == YAML_STREAM_END_EVENT);
        yaml_event_delete(&event);
    }
    yaml_parser_delete(&parser);
    fclose(out);
    free(data);
}

int main(int argc, char **argv)
{
    int i;
    for (i = 1; i < argc; i++)
        run(argv[i]);
    return 0;
}
